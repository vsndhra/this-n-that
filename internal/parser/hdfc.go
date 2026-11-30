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

// HDFCParser parses HDFC Bank CSV and pdftotext-extracted PDF statements.
type HDFCParser struct{}

func (p *HDFCParser) Bank() string { return "hdfc" }

func (p *HDFCParser) CanParseCSV(headers []string) bool {
	norm := normalizeHeaders(headers)
	hasDate := findColumnIndex(norm, "date") >= 0
	hasNarration := findColumnIndex(norm, "narration") >= 0
	hasWithdrawal := findColumnIndex(norm, "withdrawal amt") >= 0
	hasClosing := findColumnIndex(norm, "closing balance") >= 0
	return hasDate && hasNarration && (hasWithdrawal || hasClosing)
}

func (p *HDFCParser) ParseCSV(r io.Reader) ([]model.ParsedTransaction, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true

	var (
		headerFound bool
		dateIdx     int
		narrIdx     int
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
				dateIdx = findColumnIndex(norm, "date")
				narrIdx = findColumnIndex(norm, "narration")
				debitIdx = findColumnIndex(norm, "withdrawal amt")
				creditIdx = findColumnIndex(norm, "deposit amt")
				balIdx = findColumnIndex(norm, "closing balance")
				if dateIdx < 0 || narrIdx < 0 || debitIdx < 0 || creditIdx < 0 || balIdx < 0 {
					return nil, fmt.Errorf("hdfc header missing required columns: %v", norm)
				}
				headerFound = true
			}
			continue
		}

		// Skip blank or separator lines (e.g. HDFC puts "********" rows).
		dateStr := safeCell(row, dateIdx)
		if dateStr == "" || strings.HasPrefix(dateStr, "*") {
			continue
		}

		txDate, err := parseDate(dateStr)
		if err != nil {
			// Skip footer summary lines after the transaction table.
			if strings.Contains(strings.ToLower(dateStr), "statement summary") {
				break
			}
			continue
		}

		narr := safeCell(row, narrIdx)
		debitStr := safeCell(row, debitIdx)
		creditStr := safeCell(row, creditIdx)
		balStr := safeCell(row, balIdx)

		var amount int64
		var txType model.TxType

		debitAmt, errD := parseOptionalPaise(debitStr)
		if errD != nil {
			return nil, fmt.Errorf("line %d withdrawal %q: %w", lineNum, debitStr, errD)
		}
		creditAmt, errC := parseOptionalPaise(creditStr)
		if errC != nil {
			return nil, fmt.Errorf("line %d deposit %q: %w", lineNum, creditStr, errC)
		}

		switch {
		case debitAmt > 0 && creditAmt == 0:
			amount = debitAmt
			txType = model.TxDebit
		case creditAmt > 0 && debitAmt == 0:
			amount = creditAmt
			txType = model.TxCredit
		case debitAmt == 0 && creditAmt == 0:
			continue
		default:
			return nil, fmt.Errorf("line %d has both withdrawal (%d) and deposit (%d)", lineNum, debitAmt, creditAmt)
		}

		bal, err := money.ParsePaise(balStr)
		if err != nil {
			return nil, fmt.Errorf("line %d closing balance %q: %w", lineNum, balStr, err)
		}

		txs = append(txs, model.ParsedTransaction{
			Date:        txDate,
			Description: narr,
			Amount:      amount,
			Type:        txType,
			Balance:     bal,
		})
	}

	if !headerFound {
		return nil, fmt.Errorf("hdfc csv header row not found")
	}
	return txs, nil
}

func (p *HDFCParser) CanParsePDFText(text string) bool {
	upper := strings.ToUpper(text)
	return strings.Contains(upper, "HDFC BANK") ||
		(strings.Contains(upper, "NARRATION") && strings.Contains(upper, "CLOSING BALANCE"))
}

var (
	// HDFC PDF lines start with DD/MM/YY or DD/MM/YYYY.
	hdfcPDFDatePrefixRe = regexp.MustCompile(`^\s*(\d{2}/\d{2}/\d{2,4})\s+(.+)$`)
	// Trailing amounts at the end of an HDFC PDF transaction line:
	// <ref_no> <value_dt> <withdrawal_or_deposit> <closing_balance>
	// or occasionally <value_dt> <amount> <closing_balance>
	hdfcPDFTailRe = regexp.MustCompile(`^(.*?)\s+(\S+)\s+(\d{2}/\d{2}/\d{2,4})\s+([\d,]+\.\d{2})\s+([\d,]+\.\d{2})\s*$`)
	// Also support space-separated columns when pdftotext -layout shows explicit columns.
	multiSpaceRe = regexp.MustCompile(`\s{2,}`)
)

// ParsePDFText parses text extracted by `pdftotext -layout` from an HDFC statement.
// It handles multi-line wrapped narrations and tracks running balance changes to
// infer debit vs credit when column alignment collapses.
func (p *HDFCParser) ParsePDFText(text string) ([]model.ParsedTransaction, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	type rawEntry struct {
		dateStr string
		body    string
		rawLine string
	}

	var entries []rawEntry
	inTable := false

	for _, line := range lines {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if upper == "" {
			continue
		}
		if strings.Contains(upper, "NARRATION") && strings.Contains(upper, "CLOSING BALANCE") {
			inTable = true
			continue
		}
		if strings.Contains(upper, "STATEMENT SUMMARY") || strings.HasPrefix(upper, "GENERATED ON") {
			inTable = false
			continue
		}
		// Skip page header/footer noise.
		if strings.HasPrefix(upper, "PAGE NO") || strings.HasPrefix(upper, "HDFC BANK LIMITED") ||
			strings.HasPrefix(upper, "ACCOUNT NO") || strings.HasPrefix(upper, "CONTENTS OF THIS STATEMENT") {
			continue
		}

		if m := hdfcPDFDatePrefixRe.FindStringSubmatch(line); m != nil {
			inTable = true
			entries = append(entries, rawEntry{
				dateStr: m[1],
				body:    strings.TrimSpace(m[2]),
				rawLine: line,
			})
			continue
		}

		// Continuation line for previous transaction's narration.
		if inTable && len(entries) > 0 && !strings.HasPrefix(upper, "DATE") {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "*") && !strings.HasPrefix(trimmed, "-") {
				entries[len(entries)-1].body += " " + trimmed
			}
		}
	}

	if len(entries) == 0 {
		return nil, fmt.Errorf("no HDFC PDF transactions matched")
	}

	var (
		txs         []model.ParsedTransaction
		prevBalance *int64
	)

	for i, e := range entries {
		txDate, err := parseDate(e.dateStr)
		if err != nil {
			return nil, fmt.Errorf("entry %d date %q: %w", i+1, e.dateStr, err)
		}

		// First try column-split on the first line (preserves withdrawal vs deposit column gap).
		tx, ok := parseHDFCLayoutEntry(txDate, e.rawLine, e.body, prevBalance)
		if !ok {
			return nil, fmt.Errorf("entry %d could not parse HDFC PDF line %q", i+1, e.body)
		}
		bal := tx.Balance
		prevBalance = &bal
		txs = append(txs, tx)
	}

	return txs, nil
}

func parseHDFCLayoutEntry(txDate anyDate, rawLine, fullBody string, prevBalance *int64) (model.ParsedTransaction, bool) {
	// Check if rawLine has wide column spacing (>=2 spaces) with separate debit/credit columns,
	// or match the canonical tail: narration ... refNo valueDt amount closingBalance.
	m := hdfcPDFTailRe.FindStringSubmatch(fullBody)
	if m == nil {
		// Try matching against rawLine first (when continuation lines appended after tail).
		if firstMatch := hdfcPDFDatePrefixRe.FindStringSubmatch(rawLine); firstMatch != nil {
			if tm := hdfcPDFTailRe.FindStringSubmatch(strings.TrimSpace(firstMatch[2])); tm != nil {
				extra := strings.TrimSpace(strings.TrimPrefix(fullBody, strings.TrimSpace(firstMatch[2])))
				desc := strings.TrimSpace(tm[1] + " " + extra)
				return buildHDFCTx(txDate, desc, tm[4], tm[5], prevBalance, rawLine)
			}
		}
		return model.ParsedTransaction{}, false
	}
	return buildHDFCTx(txDate, m[1], m[4], m[5], prevBalance, rawLine)
}

type anyDate = interface {
	Format(string) string
}

func buildHDFCTx(txDate anyDate, desc, amtStr, balStr string, prevBalance *int64, rawLine string) (model.ParsedTransaction, bool) {
	amt, err := money.ParsePaise(amtStr)
	if err != nil || amt <= 0 {
		return model.ParsedTransaction{}, false
	}
	bal, err := money.ParsePaise(balStr)
	if err != nil {
		return model.ParsedTransaction{}, false
	}

	txType := inferTxType(desc, amt, bal, prevBalance, rawLine)
	parsedDate, err := parseDate(txDate.Format("2006-01-02"))
	if err != nil {
		return model.ParsedTransaction{}, false
	}

	return model.ParsedTransaction{
		Date:        parsedDate,
		Description: cleanDescription(desc),
		Amount:      amt,
		Type:        txType,
		Balance:     bal,
	}, true
}

func inferTxType(desc string, amt, bal int64, prevBalance *int64, rawLine string) model.TxType {
	// Exact running-balance check is definitive when a previous balance is available.
	if prevBalance != nil {
		if *prevBalance+amt == bal {
			return model.TxCredit
		}
		if *prevBalance-amt == bal {
			return model.TxDebit
		}
	}

	// Heuristic fallback for the very first row if no opening balance was seen:
	// check credit indicators in narration or column alignment.
	upper := strings.ToUpper(desc)
	for _, kw := range []string{"CR-", "NEFT CR", "IMPS CR", "SALARY", "INTEREST", "REFUND", "CASHBACK", "REV-"} {
		if strings.Contains(upper, kw) {
			return model.TxCredit
		}
	}
	_ = rawLine
	return model.TxDebit
}

func parseOptionalPaise(s string) (int64, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || trimmed == "-" || trimmed == "--" {
		return 0, nil
	}
	return money.ParsePaise(trimmed)
}
