package parser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"ledger/internal/model"
)

var (
	ErrUnsupportedBank      = errors.New("unsupported or unrecognized bank statement format")
	ErrEmptyStatement       = errors.New("statement contains no transactions")
	ErrPDFPasswordRequired  = errors.New("PDF is password-protected; provide password")
	ErrPDFIncorrectPassword = errors.New("incorrect PDF password")
)

// BankParser parses CSV and extracted PDF text for a specific bank.
type BankParser interface {
	Bank() string
	CanParseCSV(headers []string) bool
	ParseCSV(r io.Reader) ([]model.ParsedTransaction, error)
	CanParsePDFText(text string) bool
	ParsePDFText(text string) ([]model.ParsedTransaction, error)
}

// PDFTextExtractor extracts plain text from a PDF byte slice.
type PDFTextExtractor interface {
	ExtractText(ctx context.Context, pdfBytes []byte, password string) (string, error)
}

// PDFFallbackParser uses an LLM only when deterministic PDF parsing cannot handle a document.
type PDFFallbackParser interface {
	ParsePDFTextFallback(ctx context.Context, bankHint, text string) (string, []model.ParsedTransaction, error)
}

// ParseOutput holds the parsed statement metadata and normalized transactions.
type ParseOutput struct {
	Bank            string
	Format          model.Format
	Period          string
	Transactions    []model.ParsedTransaction
	UsedLLMFallback bool
}

// Registry coordinates format detection, bank selection, and parsing.
type Registry struct {
	parsers     []BankParser
	extractor   PDFTextExtractor
	pdfFallback PDFFallbackParser
}

// NewRegistry creates a parser registry with HDFC, ICICI, and SBI deterministic parsers.
func NewRegistry(extractor PDFTextExtractor, pdfFallback PDFFallbackParser) *Registry {
	return &Registry{
		parsers: []BankParser{
			&HDFCParser{},
			&ICICIParser{},
			&SBIParser{},
		},
		extractor:   extractor,
		pdfFallback: pdfFallback,
	}
}

// DetectFormat inspects magic bytes first, falling back to filename extension.
func DetectFormat(filename string, data []byte) model.Format {
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	if bytes.HasPrefix(trimmed, []byte("%PDF-")) {
		return model.FormatPDF
	}
	if strings.EqualFold(filepath.Ext(filename), ".pdf") {
		return model.FormatPDF
	}
	return model.FormatCSV
}

// ComputeFileHash returns the lowercase SHA-256 hex digest of raw file bytes.
func ComputeFileHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ComputeDedupeHash returns the deterministic SHA-256 hex digest of
// date + amount + normalized whitespace description + running balance.
func ComputeDedupeHash(date time.Time, amount int64, description string, balance int64) string {
	canonicalDesc := strings.Join(strings.Fields(strings.TrimSpace(description)), " ")
	payload := fmt.Sprintf("%s|%d|%s|%d", date.Format("2006-01-02"), amount, canonicalDesc, balance)
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

// ParseStatement detects format and bank, parses transactions, and computes dedupe hashes.
func (r *Registry) ParseStatement(ctx context.Context, filename string, data []byte, bankHint, password string) (ParseOutput, error) {
	format := DetectFormat(filename, data)
	var out ParseOutput
	out.Format = format

	switch format {
	case model.FormatCSV:
		p, err := r.selectCSVParser(data, bankHint)
		if err != nil {
			return out, err
		}
		txs, err := p.ParseCSV(bytes.NewReader(data))
		if err != nil {
			return out, fmt.Errorf("parse %s CSV: %w", p.Bank(), err)
		}
		if len(txs) == 0 {
			return out, ErrEmptyStatement
		}
		out.Bank = p.Bank()
		out.Transactions = finalizeTransactions(txs)
		out.Period = derivePeriod(out.Transactions)
		return out, nil

	case model.FormatPDF:
		if r.extractor == nil {
			return out, errors.New("PDF extractor is not configured")
		}
		text, err := r.extractor.ExtractText(ctx, data, password)
		if err != nil {
			return out, err
		}
		p := r.selectPDFParser(text, bankHint)
		if p != nil {
			txs, parseErr := p.ParsePDFText(text)
			if parseErr == nil && len(txs) > 0 {
				out.Bank = p.Bank()
				out.Transactions = finalizeTransactions(txs)
				out.Period = derivePeriod(out.Transactions)
				return out, nil
			}
		}

		// Gemini fallback only for PDFs deterministic parsers cannot handle.
		if r.pdfFallback != nil {
			bankName, txs, fbErr := r.pdfFallback.ParsePDFTextFallback(ctx, bankHint, text)
			if fbErr != nil {
				return out, fmt.Errorf("deterministic PDF parser could not parse file and LLM fallback failed: %w", fbErr)
			}
			if len(txs) == 0 {
				return out, ErrEmptyStatement
			}
			if bankName == "" {
				bankName = "unknown"
			}
			out.Bank = strings.ToLower(bankName)
			out.Transactions = finalizeTransactions(txs)
			out.Period = derivePeriod(out.Transactions)
			out.UsedLLMFallback = true
			return out, nil
		}
		return out, ErrUnsupportedBank

	default:
		return out, fmt.Errorf("unsupported format %q", format)
	}
}

func (r *Registry) selectCSVParser(data []byte, bankHint string) (BankParser, error) {
	if hint := strings.TrimSpace(strings.ToLower(bankHint)); hint != "" {
		for _, p := range r.parsers {
			if p.Bank() == hint {
				return p, nil
			}
		}
	}

	// Scan up to the first 30 lines to find a header row a bank parser recognizes.
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	for i := 0; i < 30; i++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		for _, p := range r.parsers {
			if p.CanParseCSV(rec) {
				return p, nil
			}
		}
	}
	return nil, ErrUnsupportedBank
}

func (r *Registry) selectPDFParser(text, bankHint string) BankParser {
	if hint := strings.TrimSpace(strings.ToLower(bankHint)); hint != "" {
		for _, p := range r.parsers {
			if p.Bank() == hint {
				return p
			}
		}
	}
	for _, p := range r.parsers {
		if p.CanParsePDFText(text) {
			return p
		}
	}
	return nil
}

func finalizeTransactions(txs []model.ParsedTransaction) []model.ParsedTransaction {
	for i := range txs {
		txs[i].Description = cleanDescription(txs[i].Description)
		txs[i].DedupeHash = ComputeDedupeHash(txs[i].Date, txs[i].Amount, txs[i].Description, txs[i].Balance)
	}
	return txs
}

func derivePeriod(txs []model.ParsedTransaction) string {
	if len(txs) == 0 {
		return ""
	}
	minD, maxD := txs[0].Date, txs[0].Date
	for _, tx := range txs[1:] {
		if tx.Date.Before(minD) {
			minD = tx.Date
		}
		if tx.Date.After(maxD) {
			maxD = tx.Date
		}
	}
	return minD.Format("2006-01-02") + ".." + maxD.Format("2006-01-02")
}

func cleanDescription(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// parseDate tries common Indian bank date formats.
func parseDate(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	layouts := []string{
		"02/01/06",
		"02/01/2006",
		"02-01-2006",
		"02-01-06",
		"2/1/2006",
		"2/1/06",
		"02 Jan 2006",
		"2 Jan 2006",
		"02-Jan-2006",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized date %q", raw)
}

func normalizeHeaders(headers []string) []string {
	out := make([]string, len(headers))
	for i, h := range headers {
		// Strip UTF-8 BOM if present on the first header.
		h = strings.TrimPrefix(h, "\uFEFF")
		out[i] = strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(h)), " "))
	}
	return out
}

func findColumnIndex(headers []string, candidates ...string) int {
	for i, h := range headers {
		for _, c := range candidates {
			if h == c || strings.Contains(h, c) {
				return i
			}
		}
	}
	return -1
}

func safeCell(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}
