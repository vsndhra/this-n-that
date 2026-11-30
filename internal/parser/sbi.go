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

// SBIParser parses State Bank of India CSV and pdftotext-extracted PDF statements.
type SBIParser struct{}

func (p *SBIParser) Bank() string { return "sbi" }

func (p *SBIParser) CanParseCSV(headers []string) bool {
	norm := normalizeHeaders(headers)
	hasDate := findColumnIndex(norm, "txn date") >= 0
	hasDesc := findColumnIndex(norm, "description") >= 0
	hasDebit := findColumnIndex(norm, "debit") >= 0
	hasCredit := findColumnIndex(norm, "credit") >= 0
	return hasDate && hasDesc && hasDebit && hasCredit
}

func (p *SBIParser) ParseCSV(r io.Reader) ([]model.ParsedTransaction, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	var (
		headerFound bool
		dateIdx     int
		descIdx     int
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
				dateIdx = findColumnIndex(norm, "txn date")
				descIdx = findColumnIndex(norm, "description")
				debitIdx = findColumnIndex(norm, "debit")
				creditIdx = findColumnIndex(norm, "credit")
				balIdx = findColumnIndex(norm, "balance")
				if dateIdx < 0 || descIdx < 0 || debitIdx < 0 || creditIdx < 0 || balIdx < 0 {
					return nil, fmt.Errorf("sbi header missing required columns: %v", norm)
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
			return nil, fmt.Errorf("line %d debit: %w", lineNum, err)
		}
		creditAmt, err := parseOptionalPaise(safeCell(row, creditIdx))
		if err != nil {
			return nil, fmt.Errorf("line %d credit: %w", lineNum, err)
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
			Description: safeCell(row, descIdx),
			Amount:      amount,
			Type:        txType,
			Balance:     bal,
		})
	}

	if !headerFound {
		return nil, fmt.Errorf("sbi csv header row not found")
	}
	return txs, nil
}

func (p *SBIParser) CanParsePDFText(text string) bool {
	upper := strings.ToUpper(text)
	return (strings.Contains(upper, "STATE BANK OF INDIA") || strings.Contains(upper, "SBI")) &&
		strings.Contains(upper, "TXN DATE")
}

var sbiPDFLineRe = regexp.MustCompile(`^\s*(\d{2}\s+[A-Za-z]{3}\s+\d{4}|\d{2}[-/]\d{2}[-/]\d{2,4})\s+(?:\d{2}\s+[A-Za-z]{3}\s+\d{4}\s+|\d{2}[-/]\d{2}[-/]\d{2,4}\s+)?(.+?)\s+([\d,]+\.\d{2})\s+([\d,]+\.\d{2})\s*$`)

func (p *SBIParser) ParsePDFText(text string) ([]model.ParsedTransaction, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var (
		txs     []model.ParsedTransaction
		prevBal *int64
	)

	for _, line := range lines {
		m := sbiPDFLineRe.FindStringSubmatch(line)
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
		return nil, fmt.Errorf("no SBI PDF transactions matched")
	}
	return txs, nil
}
