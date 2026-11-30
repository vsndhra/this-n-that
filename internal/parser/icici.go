package parser

import (
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strings"

	"ledger/internal/model"
	"ledger/internal/money"
)

// ICICIParser parses ICICI Bank CSV and pdftotext-extracted PDF statements.
type ICICIParser struct{}

func (p *ICICIParser) Bank() string { return "icici" }

func (p *ICICIParser) CanParseCSV(headers []string) bool {
	norm := normalizeHeaders(headers)
	hasTxDate := findColumnIndex(norm, "transaction date", "tran date") >= 0
	hasRemarks := findColumnIndex(norm, "transaction remarks", "particulars") >= 0
	hasWithdrawal := findColumnIndex(norm, "withdrawal amount") >= 0
	return hasTxDate && hasRemarks && hasWithdrawal
}

func (p *ICICIParser) ParseCSV(r io.Reader) ([]model.ParsedTransaction, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	var (
		headerFound bool
		dateIdx     int
		remIdx      int
		debitIdx    int
		creditIdx   int
		balIdx      int
		txs         []model.ParsedTransaction
	)

	lineNum := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("csv read line %d: %w", lineNum+1, err)
		}
		lineNum++

		if !headerFound {
			if p.CanParseCSV(row) {
				norm := normalizeHeaders(row)
				dateIdx = findColumnIndex(norm, "transaction date", "tran date")
				remIdx = findColumnIndex(norm, "transaction remarks", "particulars")
				debitIdx = findColumnIndex(norm, "withdrawal amount")
				creditIdx = findColumnIndex(norm, "deposit amount")
				balIdx = findColumnIndex(norm, "balance")
				if dateIdx < 0 || remIdx < 0 || debitIdx < 0 || creditIdx < 0 || balIdx < 0 {
					return nil, fmt.Errorf("icici header missing required columns: %v", norm)
				}
				headerFound = true
			}
			continue
		}

		dateStr := safeCell(row, dateIdx)
		if dateStr == "" {
			continue
		}
		txDate, err := parseDate(dateStr)
		if err != nil {
			continue
		}

		debitAmt, err := parseOptionalPaise(safeCell(row, debitIdx))
		if err != nil {
			return nil, fmt.Errorf("line %d withdrawal: %w", lineNum, err)
		}
		creditAmt, err := parseOptionalPaise(safeCell(row, creditIdx))
		if err != nil {
			return nil, fmt.Errorf("line %d deposit: %w", lineNum, err)
		}

		var amount int64
		var txType model.TxType
		switch {
		case debitAmt > 0 && creditAmt == 0:
			amount, txType = debitAmt, model.TxDebit
		case creditAmt > 0 && debitAmt == 0:
			amount, txType = creditAmt, model.TxCredit
		case debitAmt == 0 && creditAmt == 0:
			continue
		default:
			return nil, fmt.Errorf("line %d has both debit and credit", lineNum)
		}

		bal, err := money.ParsePaise(safeCell(row, balIdx))
		if err != nil {
			return nil, fmt.Errorf("line %d balance: %w", lineNum, err)
		}

		txs = append(txs, model.ParsedTransaction{
			Date:        txDate,
			Description: safeCell(row, remIdx),
			Amount:      amount,
			Type:        txType,
			Balance:     bal,
		})
	}

	if !headerFound {
		return nil, fmt.Errorf("icici csv header row not found")
	}
	return txs, nil
}

func (p *ICICIParser) CanParsePDFText(text string) bool {
	upper := strings.ToUpper(text)
	return strings.Contains(upper, "ICICI BANK") &&
		(strings.Contains(upper, "TRANSACTION REMARKS") || strings.Contains(upper, "PARTICULARS"))
}

var iciciPDFLineRe = regexp.MustCompile(`^\s*(?:\d+\s+)?(\d{2}[-/]\d{2}[-/]\d{2,4})\s+(?:\d{2}[-/]\d{2}[-/]\d{2,4}\s+)?(.+?)\s+([\d,]+\.\d{2})\s+([\d,]+\.\d{2})\s*$`)

func (p *ICICIParser) ParsePDFText(text string) ([]model.ParsedTransaction, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var (
		txs     []model.ParsedTransaction
		prevBal *int64
	)

	for _, line := range lines {
		m := iciciPDFLineRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		txDate, err := parseDate(m[1])
		if err != nil {
			continue
		}
		amt, err := money.ParsePaise(m[3])
		if err != nil || amt <= 0 {
			continue
		}
		bal, err := money.ParsePaise(m[4])
		if err != nil {
			continue
		}
		txType := inferTxType(m[2], amt, bal, prevBal, line)
		prevBal = &bal
		txs = append(txs, model.ParsedTransaction{
			Date:        txDate,
			Description: cleanDescription(m[2]),
			Amount:      amt,
			Type:        txType,
			Balance:     bal,
		})
	}
	if len(txs) == 0 {
		return nil, fmt.Errorf("no ICICI PDF transactions matched")
	}
	return txs, nil
}
