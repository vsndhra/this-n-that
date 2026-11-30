package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"ledger/internal/categorizer"
	"ledger/internal/db"
	"ledger/internal/model"
	"ledger/internal/parser"
)

const maxUploadBytes = 25 << 20 // 25 MiB

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := s.store.ListCategories(r.Context())
	if err != nil {
		s.logger.Error("list categories failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load categories")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"categories": cats})
}

type uploadStatementResponse struct {
	Statement       model.Statement                 `json:"statement"`
	InsertedCount   int                             `json:"inserted_count"`
	DuplicateCount  int                             `json:"duplicate_count"`
	ExistingFile    bool                            `json:"existing_file"`
	UsedLLMFallback bool                            `json:"used_llm_fallback"`
	Categorization  categorizer.CategorizationStats `json:"categorization"`
}

func (s *Server) handleUploadStatement(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload (max 25MB)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing multipart field 'file'")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "uploaded file is empty")
		return
	}
	if len(data) > maxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "file exceeds 25MB limit")
		return
	}

	password := r.FormValue("password")
	bankHint := r.FormValue("bank")

	parsed, err := s.parser.ParseStatement(r.Context(), header.Filename, data, bankHint, password)
	if err != nil {
		switch {
		case errors.Is(err, parser.ErrPDFPasswordRequired):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, parser.ErrPDFIncorrectPassword):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		case errors.Is(err, parser.ErrUnsupportedBank), errors.Is(err, parser.ErrEmptyStatement):
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		default:
			s.logger.Error("parse statement failed", "filename", header.Filename, "error", err)
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	prepared, catStats, err := s.categorizer.PrepareAndCategorize(r.Context(), parsed.Transactions)
	if err != nil {
		s.logger.Error("categorize statement failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to categorize transactions")
		return
	}

	stmt := model.Statement{
		FileHash: parser.ComputeFileHash(data),
		Bank:     parsed.Bank,
		Format:   parsed.Format,
		Period:   parsed.Period,
		Filename: header.Filename,
	}

	res, err := s.store.InsertStatementAndTransactions(r.Context(), stmt, prepared)
	if err != nil {
		s.logger.Error("insert statement failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save statement transactions")
		return
	}

	status := http.StatusCreated
	if res.ExistingFile {
		status = http.StatusOK
	}

	writeJSON(w, status, uploadStatementResponse{
		Statement:       res.Statement,
		InsertedCount:   res.InsertedCount,
		DuplicateCount:  res.DuplicateCount,
		ExistingFile:    res.ExistingFile,
		UsedLLMFallback: parsed.UsedLLMFallback,
		Categorization:  catStats,
	})
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var filter model.TransactionFilter

	if fromStr := strings.TrimSpace(q.Get("from")); fromStr != "" {
		t, err := time.Parse("2006-01-02", fromStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'from' date; expected YYYY-MM-DD")
			return
		}
		filter.From = &t
	}
	if toStr := strings.TrimSpace(q.Get("to")); toStr != "" {
		t, err := time.Parse("2006-01-02", toStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid 'to' date; expected YYYY-MM-DD")
			return
		}
		filter.To = &t
	}
	filter.Category = strings.TrimSpace(q.Get("category"))

	if limitStr := strings.TrimSpace(q.Get("limit")); limitStr != "" {
		v, err := strconv.Atoi(limitStr)
		if err != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "invalid 'limit'")
			return
		}
		filter.Limit = v
	}
	if offsetStr := strings.TrimSpace(q.Get("offset")); offsetStr != "" {
		v, err := strconv.Atoi(offsetStr)
		if err != nil || v < 0 {
			writeError(w, http.StatusBadRequest, "invalid 'offset'")
			return
		}
		filter.Offset = v
	}

	txs, err := s.store.ListTransactions(r.Context(), filter)
	if err != nil {
		s.logger.Error("list transactions failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to fetch transactions")
		return
	}
	if txs == nil {
		txs = []model.Transaction{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"transactions": txs,
		"count":        len(txs),
	})
}

func (s *Server) handleMonthlySummary(w http.ResponseWriter, r *http.Request) {
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	if month == "" {
		month = time.Now().Format("2006-01")
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		writeError(w, http.StatusBadRequest, "invalid 'month'; expected YYYY-MM")
		return
	}

	summary, err := s.store.GetMonthlySummary(r.Context(), month)
	if err != nil {
		s.logger.Error("monthly summary failed", "month", month, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to compute monthly summary")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleTrends(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limitMonths := 12
	limitMerchants := 10

	if mStr := strings.TrimSpace(q.Get("months")); mStr != "" {
		v, err := strconv.Atoi(mStr)
		if err != nil || v <= 0 || v > 120 {
			writeError(w, http.StatusBadRequest, "invalid 'months' (1..120)")
			return
		}
		limitMonths = v
	}
	if merchStr := strings.TrimSpace(q.Get("merchants")); merchStr != "" {
		v, err := strconv.Atoi(merchStr)
		if err != nil || v <= 0 || v > 100 {
			writeError(w, http.StatusBadRequest, "invalid 'merchants' (1..100)")
			return
		}
		limitMerchants = v
	}

	trends, err := s.store.GetTrends(r.Context(), limitMonths, limitMerchants)
	if err != nil {
		s.logger.Error("trends failed", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to compute trends")
		return
	}
	writeJSON(w, http.StatusOK, trends)
}

type patchTransactionRequest struct {
	CategoryID *int64 `json:"category_id"`
	Category   string `json:"category"`
}

func (s *Server) handlePatchTransaction(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	txID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || txID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid transaction id")
		return
	}

	var req patchTransactionRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.CategoryID == nil && strings.TrimSpace(req.Category) == "" {
		writeError(w, http.StatusBadRequest, "provide category_id or category")
		return
	}

	cat, err := s.store.ResolveCategory(r.Context(), req.CategoryID, req.Category)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "category not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := s.store.UpdateTransactionCategory(r.Context(), txID, cat.ID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "transaction not found")
			return
		}
		s.logger.Error("update transaction category failed", "tx_id", txID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update transaction")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"transaction":  updated,
		"rule_updated": updated.NormalizedMerchant != "",
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
