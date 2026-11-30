package model

import "time"

// TxType represents whether money left or entered the account.
type TxType string

const (
	TxDebit  TxType = "debit"
	TxCredit TxType = "credit"
)

// Format represents the detected input file format.
type Format string

const (
	FormatCSV Format = "csv"
	FormatPDF Format = "pdf"
)

// RuleSource tracks who created a merchant_rules entry.
type RuleSource string

const (
	SourceRule RuleSource = "rule"
	SourceLLM  RuleSource = "llm"
	SourceUser RuleSource = "user"
)

// Category represents a spending/income category.
type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// Statement represents an uploaded bank statement file.
type Statement struct {
	ID         int64     `json:"id"`
	FileHash   string    `json:"file_hash"`
	Bank       string    `json:"bank"`
	Format     Format    `json:"format"`
	Period     string    `json:"period"`
	Filename   string    `json:"filename"`
	UploadedAt time.Time `json:"uploaded_at"`
}

// ParsedTransaction is the normalized output from any bank parser before persistence.
type ParsedTransaction struct {
	Date        time.Time `json:"date"`
	Description string    `json:"description"`
	Amount      int64     `json:"amount"` // positive integer paise
	Type        TxType    `json:"type"`
	Balance     int64     `json:"balance"` // running balance in integer paise
	DedupeHash  string    `json:"dedupe_hash"`
}

// Transaction is a persisted transaction joined with its category name.
type Transaction struct {
	ID                 int64     `json:"id"`
	Date               time.Time `json:"date"`
	Description        string    `json:"description"`
	NormalizedMerchant string    `json:"normalized_merchant"`
	Amount             int64     `json:"amount"` // paise
	Type               TxType    `json:"type"`
	Balance            int64     `json:"balance"` // paise
	CategoryID         *int64    `json:"category_id,omitempty"`
	Category           string    `json:"category,omitempty"`
	StatementID        int64     `json:"statement_id"`
	DedupeHash         string    `json:"dedupe_hash"`
	CreatedAt          time.Time `json:"created_at"`
}

// MerchantRule caches a normalized merchant -> category mapping.
type MerchantRule struct {
	ID                 int64      `json:"id"`
	NormalizedMerchant string     `json:"normalized_merchant"`
	CategoryID         int64      `json:"category_id"`
	CategoryName       string     `json:"category_name,omitempty"`
	Source             RuleSource `json:"source"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// TransactionFilter specifies query filters for GET /transactions.
type TransactionFilter struct {
	From     *time.Time
	To       *time.Time
	Category string // matches category name (case-insensitive) or numeric ID
	Limit    int
	Offset   int
}

// CategoryTotal holds aggregated spend or income for one category.
type CategoryTotal struct {
	CategoryID   int64  `json:"category_id"`
	CategoryName string `json:"category_name"`
	Kind         string `json:"kind"`
	DebitPaise   int64  `json:"debit_paise"`
	CreditPaise  int64  `json:"credit_paise"`
	TxCount      int64  `json:"tx_count"`
}

// MonthlySummary is returned by GET /analytics/summary?month=YYYY-MM.
type MonthlySummary struct {
	Month       string          `json:"month"`
	IncomePaise int64           `json:"income_paise"`
	SpendPaise  int64           `json:"spend_paise"`
	NetPaise    int64           `json:"net_paise"`
	ByCategory  []CategoryTotal `json:"by_category"`
}

// MonthlySeriesPoint represents one month in GET /analytics/trends.
type MonthlySeriesPoint struct {
	Month       string `json:"month"`
	IncomePaise int64  `json:"income_paise"`
	SpendPaise  int64  `json:"spend_paise"`
	NetPaise    int64  `json:"net_paise"`
	TxCount     int64  `json:"tx_count"`
}

// TopMerchant represents a high-spend merchant in GET /analytics/trends.
type TopMerchant struct {
	Merchant   string `json:"merchant"`
	SpendPaise int64  `json:"spend_paise"`
	TxCount    int64  `json:"tx_count"`
}

// TrendsResponse is returned by GET /analytics/trends.
type TrendsResponse struct {
	Monthly      []MonthlySeriesPoint `json:"monthly"`
	TopMerchants []TopMerchant        `json:"top_merchants"`
}
