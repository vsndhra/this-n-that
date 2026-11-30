package categorizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ledger/internal/db"
	"ledger/internal/model"
)

type memRuleStore struct {
	categories []model.Category
	rules      map[string]int64
}

func newMemRuleStore() *memRuleStore {
	return &memRuleStore{
		categories: []model.Category{
			{ID: 1, Name: "Food & Dining", Kind: "expense"},
			{ID: 2, Name: "Groceries", Kind: "expense"},
			{ID: 3, Name: "Transport", Kind: "expense"},
			{ID: 4, Name: "Uncategorized", Kind: "expense"},
		},
		rules: map[string]int64{
			"Swiggy": 1,
		},
	}
}

func (m *memRuleStore) InsertStatementAndTransactions(context.Context, model.Statement, []db.TxToInsert) (db.InsertResult, error) {
	return db.InsertResult{}, nil
}
func (m *memRuleStore) ListTransactions(context.Context, model.TransactionFilter) ([]model.Transaction, error) {
	return nil, nil
}
func (m *memRuleStore) GetMonthlySummary(context.Context, string) (model.MonthlySummary, error) {
	return model.MonthlySummary{}, nil
}
func (m *memRuleStore) GetTrends(context.Context, int, int) (model.TrendsResponse, error) {
	return model.TrendsResponse{}, nil
}
func (m *memRuleStore) ListCategories(context.Context) ([]model.Category, error) {
	return m.categories, nil
}
func (m *memRuleStore) ResolveCategory(context.Context, *int64, string) (model.Category, error) {
	return model.Category{}, nil
}
func (m *memRuleStore) GetMerchantRules(_ context.Context, merchants []string) (map[string]int64, error) {
	out := make(map[string]int64)
	for _, merch := range merchants {
		if id, ok := m.rules[merch]; ok {
			out[merch] = id
		}
	}
	return out, nil
}
func (m *memRuleStore) UpsertMerchantRules(_ context.Context, rules []model.MerchantRule) error {
	for _, r := range rules {
		m.rules[r.NormalizedMerchant] = r.CategoryID
	}
	return nil
}
func (m *memRuleStore) UpdateTransactionCategory(context.Context, int64, int64) (model.Transaction, error) {
	return model.Transaction{}, nil
}

type spyClassifier struct {
	calls [][]string
}

func (s *spyClassifier) ClassifyMerchants(_ context.Context, merchants []string, _ []string) (map[string]string, error) {
	cp := append([]string(nil), merchants...)
	s.calls = append(s.calls, cp)
	out := make(map[string]string, len(merchants))
	for _, m := range merchants {
		if strings.Contains(m, "Zepto") {
			out[m] = "Groceries"
		} else {
			out[m] = "Transport"
		}
	}
	return out, nil
}

func TestCategorizerUsesCacheAndBatchesUnseenPrivacySafe(t *testing.T) {
	store := newMemRuleStore()
	spy := &spyClassifier{}
	svc := NewService(store, spy, nil)

	// Build 1 cached merchant ("Swiggy") + 80 unseen merchants so batchSize=75 splits into 75 + 5.
	parsed := []model.ParsedTransaction{
		{
			Date:        time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Description: "UPI-SWIGGY-SWIGGY@ICICI-HDFC0000123-600123456789-FOOD",
			Amount:      45000,
			Type:        model.TxDebit,
			Balance:     100000,
		},
		{
			Date:        time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
			Description: "UPI-SWIGGY-SWIGGY@ICICI-HDFC0000123-600999888777-DINNER",
			Amount:      35000,
			Type:        model.TxDebit,
			Balance:     65000,
		},
	}
	for i := 1; i <= 80; i++ {
		name := fmt.Sprintf("METRO%d", i)
		if i == 1 {
			name = "ZEPTO"
		}
		parsed = append(parsed, model.ParsedTransaction{
			Date:        time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC),
			Description: fmt.Sprintf("UPI-%s-%s@OKAXIS-UTIB0000111-987654321%02d", name, name, i),
			Amount:      10000,
			Type:        model.TxDebit,
			Balance:     50000,
		})
	}

	out, stats, err := svc.PrepareAndCategorize(context.Background(), parsed)
	if err != nil {
		t.Fatalf("PrepareAndCategorize failed: %v", err)
	}

	if stats.LLMBatches != 2 {
		t.Fatalf("LLMBatches = %d, want 2 (75 + 5)", stats.LLMBatches)
	}
	if len(spy.calls) != 2 || len(spy.calls[0]) != 75 || len(spy.calls[1]) != 5 {
		t.Fatalf("unexpected batch sizes: %v", spy.calls)
	}

	// Ensure cached merchant "Swiggy" was never sent to LLM and no VPA/IFSC leaked.
	for _, batch := range spy.calls {
		for _, m := range batch {
			if m == "Swiggy" {
				t.Fatal("cached merchant Swiggy should not have been sent to LLM")
			}
			if strings.Contains(m, "@") || strings.Contains(m, "HDFC0") || strings.Contains(m, "987654") {
				t.Fatalf("privacy leak in LLM input: %q", m)
			}
		}
	}

	// Verify Zepto got persisted in merchant_rules and assigned Groceries (ID 2).
	if store.rules["Zepto"] != 2 {
		t.Fatalf("expected Zepto saved in merchant_rules with ID 2, got %d", store.rules["Zepto"])
	}
	if *out[0].CategoryID != 1 || *out[2].CategoryID != 2 {
		t.Fatalf("unexpected assigned category IDs: swiggy=%d zepto=%d", *out[0].CategoryID, *out[2].CategoryID)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGeminiClientHTTPJSON(t *testing.T) {
	client := NewGeminiClient("test-key", "gemini-2.5-flash")
	client.HTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body geminiRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			prompt := body.Contents[0].Parts[0].Text
			if !strings.Contains(prompt, "Zepto") {
				t.Fatalf("expected merchant Zepto in prompt, got %s", prompt)
			}
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			_, _ = rec.WriteString(`{
				"candidates": [{
					"content": {
						"parts": [{
							"text": "{\"mappings\":[{\"merchant\":\"Zepto\",\"category\":\"Groceries\"}]}"
						}]
					}
				}]
			}`)
			return rec.Result(), nil
		}),
	}

	got, err := client.ClassifyMerchants(context.Background(), []string{"Zepto"}, []string{"Groceries", "Uncategorized"})
	if err != nil {
		t.Fatalf("ClassifyMerchants failed: %v", err)
	}
	if got["Zepto"] != "Groceries" {
		t.Fatalf("got %q, want Groceries", got["Zepto"])
	}
}
