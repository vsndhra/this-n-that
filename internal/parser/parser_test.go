package parser

import (
	"context"
	"os"
	"strings"
	"testing"

	"ledger/internal/model"
)

type stubExtractor struct {
	text string
	err  error
}

func (s *stubExtractor) ExtractText(_ context.Context, _ []byte, _ string) (string, error) {
	return s.text, s.err
}

type stubPDFFallback struct {
	called bool
	bank   string
	txs    []model.ParsedTransaction
	err    error
}

func (s *stubPDFFallback) ParsePDFTextFallback(_ context.Context, _ string, _ string) (string, []model.ParsedTransaction, error) {
	s.called = true
	return s.bank, s.txs, s.err
}

func TestParseHDFCRedactedCSV(t *testing.T) {
	data, err := os.ReadFile("testdata/hdfc_redacted.csv")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	reg := NewRegistry(nil, nil)
	out, err := reg.ParseStatement(context.Background(), "hdfc_jan_2026.csv", data, "", "")
	if err != nil {
		t.Fatalf("ParseStatement failed: %v", err)
	}

	if out.Bank != "hdfc" {
		t.Fatalf("bank = %q, want hdfc", out.Bank)
	}
	if out.Format != model.FormatCSV {
		t.Fatalf("format = %q, want csv", out.Format)
	}
	if out.Period != "2026-01-01..2026-01-07" {
		t.Fatalf("period = %q, want 2026-01-01..2026-01-07", out.Period)
	}
	if len(out.Transactions) != 5 {
		t.Fatalf("got %d transactions, want 5", len(out.Transactions))
	}

	tx0 := out.Transactions[0]
	if tx0.Amount != 48550 || tx0.Type != model.TxDebit || tx0.Balance != 4951450 {
		t.Fatalf("tx0 = %+v, unexpected amounts", tx0)
	}
	if tx0.DedupeHash == "" {
		t.Fatal("tx0 dedupe hash is empty")
	}

	tx2 := out.Transactions[2]
	if tx2.Amount != 12500000 || tx2.Type != model.TxCredit || tx2.Balance != 17327450 {
		t.Fatalf("tx2 salary = %+v, unexpected", tx2)
	}

	// Re-parsing the same statement must yield identical dedupe hashes.
	out2, err := reg.ParseStatement(context.Background(), "overlap.csv", data, "", "")
	if err != nil {
		t.Fatalf("second parse failed: %v", err)
	}
	for i := range out.Transactions {
		if out.Transactions[i].DedupeHash != out2.Transactions[i].DedupeHash {
			t.Fatalf("dedupe hash mismatch at %d", i)
		}
	}
}

func TestParseICICICSV(t *testing.T) {
	csvData := `S No.,Value Date,Transaction Date,Cheque Number,Transaction Remarks,Withdrawal Amount (INR ),Deposit Amount (INR ),Balance (INR )
1,10/01/2026,10/01/2026,-,UPI/SWIGGY/123456/FOOD,,0.00,25000.00
2,11/01/2026,11/01/2026,-,UPI/UBER/987654/RIDE,325.75,0.00,24674.25
3,12/01/2026,12/01/2026,-,NEFT/REFUND,0.00,150.00,24824.25`

	reg := NewRegistry(nil, nil)
	out, err := reg.ParseStatement(context.Background(), "icici.csv", []byte(csvData), "", "")
	if err != nil {
		t.Fatalf("ParseStatement failed: %v", err)
	}
	if out.Bank != "icici" {
		t.Fatalf("bank = %q, want icici", out.Bank)
	}
	if len(out.Transactions) != 2 {
		t.Fatalf("got %d transactions, want 2", len(out.Transactions))
	}
	if out.Transactions[0].Amount != 32575 || out.Transactions[0].Type != model.TxDebit {
		t.Fatalf("tx0 = %+v", out.Transactions[0])
	}
	if out.Transactions[1].Amount != 15000 || out.Transactions[1].Type != model.TxCredit {
		t.Fatalf("tx1 = %+v", out.Transactions[1])
	}
}

func TestParseHDFCPDFDeterministicAndNoLLMFallback(t *testing.T) {
	pdfText := `HDFC BANK LIMITED
Account No: XXXXXX1234
Date       Narration                                      Chq./Ref.No.    Value Dt   Withdrawal Amt.  Deposit Amt.  Closing Balance
01/01/26   UPI-SWIGGY-SWIGGY@ICICI-REF111                 0000111         01/01/26   500.00                         9500.00
           ORDER 99123
02/01/26   NEFT CR-EMPLOYER SALARY                        REF222          02/01/26                    50000.00      59500.00
03/01/26   UPI-AIRTEL-AIRTEL@YESB-REF333                  0000333         03/01/26   799.00                         58701.00
Statement Summary`

	fb := &stubPDFFallback{}
	reg := NewRegistry(&stubExtractor{text: pdfText}, fb)

	out, err := reg.ParseStatement(context.Background(), "hdfc.pdf", []byte("%PDF-1.4\n..."), "", "")
	if err != nil {
		t.Fatalf("ParseStatement PDF failed: %v", err)
	}
	if fb.called {
		t.Fatal("LLM fallback should NOT be called when deterministic HDFC PDF parser succeeds")
	}
	if out.UsedLLMFallback {
		t.Fatal("UsedLLMFallback should be false")
	}
	if len(out.Transactions) != 3 {
		t.Fatalf("got %d transactions, want 3", len(out.Transactions))
	}
	if !strings.Contains(out.Transactions[0].Description, "ORDER 99123") {
		t.Fatalf("expected wrapped narration to be joined, got %q", out.Transactions[0].Description)
	}
	if out.Transactions[1].Type != model.TxCredit || out.Transactions[1].Amount != 5000000 {
		t.Fatalf("expected credit inferred from balance delta, got %+v", out.Transactions[1])
	}
	if out.Transactions[2].Type != model.TxDebit || out.Transactions[2].Amount != 79900 {
		t.Fatalf("expected debit inferred from balance delta, got %+v", out.Transactions[2])
	}
}

func TestParsePDFLegacyFallbackUsedOnlyWhenParserFails(t *testing.T) {
	fb := &stubPDFFallback{
		bank: "kotak",
		txs: []model.ParsedTransaction{
			{
				Description: "UPI-AMAZON-123",
				Amount:      99900,
				Type:        model.TxDebit,
				Balance:     100000,
			},
		},
	}
	reg := NewRegistry(&stubExtractor{text: "KOTAK MAHINDRA BANK\nsome custom layout"}, fb)

	out, err := reg.ParseStatement(context.Background(), "kotak.pdf", []byte("%PDF-1.7\n"), "", "")
	if err != nil {
		t.Fatalf("ParseStatement fallback failed: %v", err)
	}
	if !fb.called || !out.UsedLLMFallback || out.Bank != "kotak" {
		t.Fatalf("expected fallback to be used, got %+v", out)
	}
}
