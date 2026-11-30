package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"ledger/internal/categorizer"
	"ledger/internal/db"
	"ledger/internal/model"
	"ledger/internal/parser"
)

type memoryStore struct {
	categories []model.Category
	statements []model.Statement
	txs        []model.Transaction
	dedupeSet  map[string]struct{}
	rules      map[string]int64
	nextStmtID int64
	nextTxID   int64
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		categories: []model.Category{
			{ID: 1, Name: "Food & Dining", Kind: "expense"},
			{ID: 2, Name: "Groceries", Kind: "expense"},
			{ID: 3, Name: "Salary & Income", Kind: "income"},
			{ID: 4, Name: "Investments & Savings", Kind: "transfer"},
			{ID: 5, Name: "Uncategorized", Kind: "expense"},
		},
		dedupeSet:  make(map[string]struct{}),
		rules:      make(map[string]int64),
		nextStmtID: 1,
		nextTxID:   1,
	}
}

func (m *memoryStore) catName(id *int64) string {
	if id == nil {
		return ""
	}
	for _, c := range m.categories {
		if c.ID == *id {
			return c.Name
		}
	}
	return ""
}

func (m *memoryStore) InsertStatementAndTransactions(_ context.Context, stmt model.Statement, txs []db.TxToInsert) (db.InsertResult, error) {
	var res db.InsertResult
	for _, existing := range m.statements {
		if existing.FileHash == stmt.FileHash {
			res.Statement = existing
			res.ExistingFile = true
			break
		}
	}
	if !res.ExistingFile {
		stmt.ID = m.nextStmtID
		m.nextStmtID++
		stmt.UploadedAt = time.Now().UTC()
		m.statements = append(m.statements, stmt)
		res.Statement = stmt
	}

	for _, tx := range txs {
		if _, dup := m.dedupeSet[tx.DedupeHash]; dup {
			res.DuplicateCount++
			continue
		}
		m.dedupeSet[tx.DedupeHash] = struct{}{}
		id := m.nextTxID
		m.nextTxID++
		m.txs = append(m.txs, model.Transaction{
			ID:                 id,
			Date:               tx.Date,
			Description:        tx.Description,
			NormalizedMerchant: tx.NormalizedMerchant,
			Amount:             tx.Amount,
			Type:               tx.Type,
			Balance:            tx.Balance,
			CategoryID:         tx.CategoryID,
			Category:           m.catName(tx.CategoryID),
			StatementID:        res.Statement.ID,
			DedupeHash:         tx.DedupeHash,
			CreatedAt:          time.Now().UTC(),
		})
		res.InsertedCount++
	}
	return res, nil
}

func (m *memoryStore) ListTransactions(_ context.Context, f model.TransactionFilter) ([]model.Transaction, error) {
	var out []model.Transaction
	for _, tx := range m.txs {
		if f.From != nil && tx.Date.Before(*f.From) {
			continue
		}
		if f.To != nil && tx.Date.After(*f.To) {
			continue
		}
		if f.Category != "" {
			if id, err := strconv.ParseInt(f.Category, 10, 64); err == nil {
				if tx.CategoryID == nil || *tx.CategoryID != id {
					continue
				}
			} else if !strings.EqualFold(tx.Category, f.Category) {
				continue
			}
		}
		out = append(out, tx)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (m *memoryStore) GetMonthlySummary(_ context.Context, month string) (model.MonthlySummary, error) {
	summary := model.MonthlySummary{Month: month, ByCategory: []model.CategoryTotal{}}
	byCat := make(map[int64]*model.CategoryTotal)
	for _, tx := range m.txs {
		if tx.Date.Format("2006-01") != month {
			continue
		}
		if tx.Type == model.TxCredit {
			summary.IncomePaise += tx.Amount
		} else {
			summary.SpendPaise += tx.Amount
		}
		var cid int64
		if tx.CategoryID != nil {
			cid = *tx.CategoryID
		}
		ct, ok := byCat[cid]
		if !ok {
			ct = &model.CategoryTotal{CategoryID: cid, CategoryName: tx.Category}
			byCat[cid] = ct
		}
		if tx.Type == model.TxCredit {
			ct.CreditPaise += tx.Amount
		} else {
			ct.DebitPaise += tx.Amount
		}
		ct.TxCount++
	}
	summary.NetPaise = summary.IncomePaise - summary.SpendPaise
	for _, ct := range byCat {
		summary.ByCategory = append(summary.ByCategory, *ct)
	}
	return summary, nil
}

func (m *memoryStore) GetTrends(_ context.Context, _, _ int) (model.TrendsResponse, error) {
	monthly := make(map[string]*model.MonthlySeriesPoint)
	merchants := make(map[string]*model.TopMerchant)
	for _, tx := range m.txs {
		mo := tx.Date.Format("2006-01")
		pt, ok := monthly[mo]
		if !ok {
			pt = &model.MonthlySeriesPoint{Month: mo}
			monthly[mo] = pt
		}
		if tx.Type == model.TxCredit {
			pt.IncomePaise += tx.Amount
		} else {
			pt.SpendPaise += tx.Amount
			tm, ok := merchants[tx.NormalizedMerchant]
			if !ok {
				tm = &model.TopMerchant{Merchant: tx.NormalizedMerchant}
				merchants[tx.NormalizedMerchant] = tm
			}
			tm.SpendPaise += tx.Amount
			tm.TxCount++
		}
		pt.NetPaise = pt.IncomePaise - pt.SpendPaise
		pt.TxCount++
	}
	resp := model.TrendsResponse{}
	for _, pt := range monthly {
		resp.Monthly = append(resp.Monthly, *pt)
	}
	for _, tm := range merchants {
		resp.TopMerchants = append(resp.TopMerchants, *tm)
	}
	sort.Slice(resp.TopMerchants, func(i, j int) bool {
		return resp.TopMerchants[i].SpendPaise > resp.TopMerchants[j].SpendPaise
	})
	return resp, nil
}

func (m *memoryStore) ListCategories(_ context.Context) ([]model.Category, error) {
	return m.categories, nil
}

func (m *memoryStore) ResolveCategory(_ context.Context, id *int64, name string) (model.Category, error) {
	for _, c := range m.categories {
		if id != nil && c.ID == *id {
			return c, nil
		}
		if name != "" && strings.EqualFold(c.Name, strings.TrimSpace(name)) {
			return c, nil
		}
	}
	return model.Category{}, db.ErrNotFound
}

func (m *memoryStore) GetMerchantRules(_ context.Context, merchants []string) (map[string]int64, error) {
	out := make(map[string]int64)
	for _, k := range merchants {
		if id, ok := m.rules[k]; ok {
			out[k] = id
		}
	}
	return out, nil
}

func (m *memoryStore) UpsertMerchantRules(_ context.Context, rules []model.MerchantRule) error {
	for _, r := range rules {
		m.rules[r.NormalizedMerchant] = r.CategoryID
	}
	return nil
}

func (m *memoryStore) UpdateTransactionCategory(_ context.Context, txID int64, categoryID int64) (model.Transaction, error) {
	for i := range m.txs {
		if m.txs[i].ID == txID {
			cid := categoryID
			m.txs[i].CategoryID = &cid
			m.txs[i].Category = m.catName(&cid)
			if m.txs[i].NormalizedMerchant != "" {
				m.rules[m.txs[i].NormalizedMerchant] = categoryID
			}
			return m.txs[i], nil
		}
	}
	return model.Transaction{}, db.ErrNotFound
}

type staticClassifier struct{}

func (s *staticClassifier) ClassifyMerchants(_ context.Context, merchants []string, _ []string) (map[string]string, error) {
	out := make(map[string]string, len(merchants))
	for _, m := range merchants {
		switch {
		case strings.Contains(m, "Swiggy"), strings.Contains(m, "Blue Tokai"):
			out[m] = "Food & Dining"
		case strings.Contains(m, "Zepto"):
			out[m] = "Groceries"
		case strings.Contains(m, "Acme"):
			out[m] = "Salary & Income"
		case strings.Contains(m, "Mutual Fund"):
			out[m] = "Investments & Savings"
		default:
			out[m] = "Uncategorized"
		}
	}
	return out, nil
}

func makeMultipartUpload(t *testing.T, filename string, data []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/statements", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestEndToEndPipelineEndpoints(t *testing.T) {
	store := newMemoryStore()
	reg := parser.NewRegistry(nil, nil)
	catSvc := categorizer.NewService(store, &staticClassifier{}, nil)
	srv := NewServer(store, reg, catSvc, nil)
	h := srv.Router()

	csvBytes, err := os.ReadFile("../parser/testdata/hdfc_redacted.csv")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	// 1. Upload HDFC CSV statement.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, makeMultipartUpload(t, "hdfc_jan.csv", csvBytes))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /statements status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var upResp uploadStatementResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if upResp.InsertedCount != 5 || upResp.DuplicateCount != 0 {
		t.Fatalf("unexpected counts: %+v", upResp)
	}

	// 2. Re-upload overlapping statement (exact same rows + 1 extra row) -> only 1 new inserted!
	overlapping := append([]byte(nil), csvBytes...)
	overlapping = append(overlapping, []byte("08/01/26,UPI-SWIGGY-SWIGGY@ICICI-HDFC0000123-600999111222-SNACKS,0000600999111222,08/01/26,250.00,,157684.50\n")...)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, makeMultipartUpload(t, "hdfc_jan_overlap.csv", overlapping))
	if rec2.Code != http.StatusCreated {
		t.Fatalf("POST /statements overlap status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	var upResp2 uploadStatementResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &upResp2); err != nil {
		t.Fatalf("decode overlap response: %v", err)
	}
	if upResp2.InsertedCount != 1 || upResp2.DuplicateCount != 5 {
		t.Fatalf("overlap dedupe failed: inserted=%d dup=%d", upResp2.InsertedCount, upResp2.DuplicateCount)
	}

	// 3. Query filtered transactions.
	recTx := httptest.NewRecorder()
	h.ServeHTTP(recTx, httptest.NewRequest(http.MethodGet, "/transactions?from=2026-01-01&to=2026-01-31&category=Groceries", nil))
	if recTx.Code != http.StatusOK {
		t.Fatalf("GET /transactions status = %d", recTx.Code)
	}
	var txResp struct {
		Transactions []model.Transaction `json:"transactions"`
		Count        int                 `json:"count"`
	}
	if err := json.Unmarshal(recTx.Body.Bytes(), &txResp); err != nil {
		t.Fatalf("decode tx list: %v", err)
	}
	if txResp.Count != 1 || txResp.Transactions[0].NormalizedMerchant != "Zepto" {
		t.Fatalf("unexpected filtered txs: %+v", txResp)
	}

	// 4. Monthly summary.
	recSum := httptest.NewRecorder()
	h.ServeHTTP(recSum, httptest.NewRequest(http.MethodGet, "/analytics/summary?month=2026-01", nil))
	if recSum.Code != http.StatusOK {
		t.Fatalf("GET /analytics/summary status = %d", recSum.Code)
	}
	var sumResp model.MonthlySummary
	if err := json.Unmarshal(recSum.Body.Bytes(), &sumResp); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	// Income = 125000.00 (12500000 paise); Spend = 485.50 + 1240 + 340 + 15000 + 250 = 17315.50 (1731550 paise)
	if sumResp.IncomePaise != 12500000 || sumResp.SpendPaise != 1731550 {
		t.Fatalf("unexpected summary totals: %+v", sumResp)
	}

	// 5. Trends.
	recTrends := httptest.NewRecorder()
	h.ServeHTTP(recTrends, httptest.NewRequest(http.MethodGet, "/analytics/trends", nil))
	if recTrends.Code != http.StatusOK {
		t.Fatalf("GET /analytics/trends status = %d", recTrends.Code)
	}
	var trendsResp model.TrendsResponse
	if err := json.Unmarshal(recTrends.Body.Bytes(), &trendsResp); err != nil {
		t.Fatalf("decode trends: %v", err)
	}
	if len(trendsResp.Monthly) != 1 || len(trendsResp.TopMerchants) == 0 {
		t.Fatalf("unexpected trends: %+v", trendsResp)
	}

	// 6. PATCH /transactions/{id} writes back to merchant_rules.
	patchBody := bytes.NewBufferString(`{"category":"Food & Dining"}`)
	patchReq := httptest.NewRequest(http.MethodPatch, "/transactions/"+strconv.FormatInt(txResp.Transactions[0].ID, 10), patchBody)
	patchReq.Header.Set("Content-Type", "application/json")
	recPatch := httptest.NewRecorder()
	h.ServeHTTP(recPatch, patchReq)
	if recPatch.Code != http.StatusOK {
		t.Fatalf("PATCH /transactions status = %d, body = %s", recPatch.Code, recPatch.Body.String())
	}
	if store.rules["Zepto"] != 1 {
		t.Fatalf("expected merchant_rules['Zepto'] updated to Food & Dining (1), got %d", store.rules["Zepto"])
	}

	// 7. CORS preflight check for frontend dev origin.
	preReq := httptest.NewRequest(http.MethodOptions, "/transactions", nil)
	preReq.Header.Set("Origin", "http://localhost:5173")
	recPre := httptest.NewRecorder()
	h.ServeHTTP(recPre, preReq)
	if recPre.Code != http.StatusNoContent || recPre.Header().Get("Access-Control-Allow-Origin") != "http://localhost:5173" {
		t.Fatalf("unexpected CORS preflight response: status=%d allow-origin=%q", recPre.Code, recPre.Header().Get("Access-Control-Allow-Origin"))
	}
}
