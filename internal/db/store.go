package db

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"ledger/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
)

// InsertResult reports how many transactions were inserted vs skipped as duplicates.
type InsertResult struct {
	Statement      model.Statement
	InsertedCount  int
	DuplicateCount int
	ExistingFile   bool
}

// TxToInsert carries a parsed transaction enriched with its normalized merchant
// and resolved category ID ready for database insertion.
type TxToInsert struct {
	model.ParsedTransaction
	NormalizedMerchant string
	CategoryID         *int64
}

// Store defines the persistence operations required by the API and categorizer.
type Store interface {
	InsertStatementAndTransactions(ctx context.Context, stmt model.Statement, txs []TxToInsert) (InsertResult, error)
	ListTransactions(ctx context.Context, f model.TransactionFilter) ([]model.Transaction, error)
	GetMonthlySummary(ctx context.Context, month string) (model.MonthlySummary, error)
	GetTrends(ctx context.Context, limitMonths, limitMerchants int) (model.TrendsResponse, error)
	ListCategories(ctx context.Context) ([]model.Category, error)
	ResolveCategory(ctx context.Context, id *int64, name string) (model.Category, error)
	GetMerchantRules(ctx context.Context, merchants []string) (map[string]int64, error)
	UpsertMerchantRules(ctx context.Context, rules []model.MerchantRule) error
	UpdateTransactionCategory(ctx context.Context, txID int64, categoryID int64) (model.Transaction, error)
}

// PgStore implements Store backed by PostgreSQL via pgx.
type PgStore struct {
	pool *pgxpool.Pool
}

// NewPgStore creates a new PgStore.
func NewPgStore(pool *pgxpool.Pool) *PgStore {
	return &PgStore{pool: pool}
}

// InsertStatementAndTransactions inserts the statement metadata (or reuses an
// existing statement if file_hash already exists) and inserts all non-duplicate
// transactions in a single SQL transaction.
func (s *PgStore) InsertStatementAndTransactions(ctx context.Context, stmt model.Statement, txs []TxToInsert) (InsertResult, error) {
	var res InsertResult

	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = dbTx.Rollback(ctx) }()

	// Check whether this exact file was uploaded before.
	err = dbTx.QueryRow(ctx, `
		SELECT id, file_hash, bank, format, period, filename, uploaded_at
		FROM statements
		WHERE file_hash = $1
	`, stmt.FileHash).Scan(
		&res.Statement.ID,
		&res.Statement.FileHash,
		&res.Statement.Bank,
		&res.Statement.Format,
		&res.Statement.Period,
		&res.Statement.Filename,
		&res.Statement.UploadedAt,
	)
	if err == nil {
		res.ExistingFile = true
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return res, fmt.Errorf("lookup statement by hash: %w", err)
	} else {
		err = dbTx.QueryRow(ctx, `
			INSERT INTO statements (file_hash, bank, format, period, filename)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, file_hash, bank, format, period, filename, uploaded_at
		`, stmt.FileHash, stmt.Bank, string(stmt.Format), stmt.Period, stmt.Filename).Scan(
			&res.Statement.ID,
			&res.Statement.FileHash,
			&res.Statement.Bank,
			&res.Statement.Format,
			&res.Statement.Period,
			&res.Statement.Filename,
			&res.Statement.UploadedAt,
		)
		if err != nil {
			return res, fmt.Errorf("insert statement: %w", err)
		}
	}

	for _, tx := range txs {
		tag, err := dbTx.Exec(ctx, `
			INSERT INTO transactions (
				date, description, normalized_merchant, amount, type, balance,
				category_id, statement_id, dedupe_hash
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (dedupe_hash) DO NOTHING
		`, tx.Date, tx.Description, tx.NormalizedMerchant, tx.Amount, string(tx.Type),
			tx.Balance, tx.CategoryID, res.Statement.ID, tx.DedupeHash)
		if err != nil {
			return res, fmt.Errorf("insert transaction: %w", err)
		}
		if tag.RowsAffected() == 1 {
			res.InsertedCount++
		} else {
			res.DuplicateCount++
		}
	}

	if err := dbTx.Commit(ctx); err != nil {
		return res, fmt.Errorf("commit tx: %w", err)
	}
	return res, nil
}

// ListTransactions returns transactions filtered by optional date range and category.
func (s *PgStore) ListTransactions(ctx context.Context, f model.TransactionFilter) ([]model.Transaction, error) {
	var where []string
	var args []any

	if f.From != nil {
		args = append(args, *f.From)
		where = append(where, fmt.Sprintf("t.date >= $%d", len(args)))
	}
	if f.To != nil {
		args = append(args, *f.To)
		where = append(where, fmt.Sprintf("t.date <= $%d", len(args)))
	}
	if cat := strings.TrimSpace(f.Category); cat != "" {
		if id, err := strconv.ParseInt(cat, 10, 64); err == nil {
			args = append(args, id)
			where = append(where, fmt.Sprintf("t.category_id = $%d", len(args)))
		} else {
			args = append(args, cat)
			where = append(where, fmt.Sprintf("LOWER(c.name) = LOWER($%d)", len(args)))
		}
	}

	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	query := `
		SELECT t.id, t.date, t.description, t.normalized_merchant, t.amount, t.type,
		       t.balance, t.category_id, COALESCE(c.name, ''), t.statement_id,
		       t.dedupe_hash, t.created_at
		FROM transactions t
		LEFT JOIN categories c ON c.id = t.category_id
	`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, limit, offset)
	query += fmt.Sprintf(" ORDER BY t.date DESC, t.id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()

	var out []model.Transaction
	for rows.Next() {
		var tx model.Transaction
		var txType string
		if err := rows.Scan(
			&tx.ID,
			&tx.Date,
			&tx.Description,
			&tx.NormalizedMerchant,
			&tx.Amount,
			&txType,
			&tx.Balance,
			&tx.CategoryID,
			&tx.Category,
			&tx.StatementID,
			&tx.DedupeHash,
			&tx.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan transaction: %w", err)
		}
		tx.Type = model.TxType(txType)
		out = append(out, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions: %w", err)
	}
	return out, nil
}

// GetMonthlySummary computes income vs spend and category totals for a YYYY-MM month.
func (s *PgStore) GetMonthlySummary(ctx context.Context, month string) (model.MonthlySummary, error) {
	start, err := time.Parse("2006-01", month)
	if err != nil {
		return model.MonthlySummary{}, fmt.Errorf("invalid month %q (expected YYYY-MM): %w", month, err)
	}
	end := start.AddDate(0, 1, 0)

	summary := model.MonthlySummary{
		Month:      month,
		ByCategory: []model.CategoryTotal{},
	}

	err = s.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN type = 'credit' THEN amount ELSE 0 END), 0) AS income_paise,
			COALESCE(SUM(CASE WHEN type = 'debit' THEN amount ELSE 0 END), 0) AS spend_paise
		FROM transactions
		WHERE date >= $1 AND date < $2
	`, start, end).Scan(&summary.IncomePaise, &summary.SpendPaise)
	if err != nil {
		return summary, fmt.Errorf("query monthly totals: %w", err)
	}
	summary.NetPaise = summary.IncomePaise - summary.SpendPaise

	rows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(c.id, 0) AS category_id,
			COALESCE(c.name, 'Uncategorized') AS category_name,
			COALESCE(c.kind, 'expense') AS kind,
			COALESCE(SUM(CASE WHEN t.type = 'debit' THEN t.amount ELSE 0 END), 0) AS debit_paise,
			COALESCE(SUM(CASE WHEN t.type = 'credit' THEN t.amount ELSE 0 END), 0) AS credit_paise,
			COUNT(*) AS tx_count
		FROM transactions t
		LEFT JOIN categories c ON c.id = t.category_id
		WHERE t.date >= $1 AND t.date < $2
		GROUP BY COALESCE(c.id, 0), COALESCE(c.name, 'Uncategorized'), COALESCE(c.kind, 'expense')
		ORDER BY debit_paise DESC, credit_paise DESC, category_name ASC
	`, start, end)
	if err != nil {
		return summary, fmt.Errorf("query category summary: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var ct model.CategoryTotal
		if err := rows.Scan(&ct.CategoryID, &ct.CategoryName, &ct.Kind, &ct.DebitPaise, &ct.CreditPaise, &ct.TxCount); err != nil {
			return summary, fmt.Errorf("scan category summary: %w", err)
		}
		summary.ByCategory = append(summary.ByCategory, ct)
	}
	return summary, rows.Err()
}

// GetTrends returns monthly income/spend series and top debit merchants.
func (s *PgStore) GetTrends(ctx context.Context, limitMonths, limitMerchants int) (model.TrendsResponse, error) {
	if limitMonths <= 0 {
		limitMonths = 12
	}
	if limitMerchants <= 0 {
		limitMerchants = 10
	}

	resp := model.TrendsResponse{
		Monthly:      []model.MonthlySeriesPoint{},
		TopMerchants: []model.TopMerchant{},
	}

	mRows, err := s.pool.Query(ctx, `
		SELECT
			TO_CHAR(DATE_TRUNC('month', date), 'YYYY-MM') AS month,
			COALESCE(SUM(CASE WHEN type = 'credit' THEN amount ELSE 0 END), 0) AS income_paise,
			COALESCE(SUM(CASE WHEN type = 'debit' THEN amount ELSE 0 END), 0) AS spend_paise,
			COUNT(*) AS tx_count
		FROM transactions
		GROUP BY DATE_TRUNC('month', date)
		ORDER BY DATE_TRUNC('month', date) DESC
		LIMIT $1
	`, limitMonths)
	if err != nil {
		return resp, fmt.Errorf("query monthly trends: %w", err)
	}
	defer mRows.Close()

	for mRows.Next() {
		var pt model.MonthlySeriesPoint
		if err := mRows.Scan(&pt.Month, &pt.IncomePaise, &pt.SpendPaise, &pt.TxCount); err != nil {
			return resp, fmt.Errorf("scan monthly trend: %w", err)
		}
		pt.NetPaise = pt.IncomePaise - pt.SpendPaise
		resp.Monthly = append(resp.Monthly, pt)
	}
	if err := mRows.Err(); err != nil {
		return resp, fmt.Errorf("iterate monthly trends: %w", err)
	}

	// Reverse so series is chronological (oldest -> newest).
	for i, j := 0, len(resp.Monthly)-1; i < j; i, j = i+1, j-1 {
		resp.Monthly[i], resp.Monthly[j] = resp.Monthly[j], resp.Monthly[i]
	}

	tRows, err := s.pool.Query(ctx, `
		SELECT
			normalized_merchant,
			COALESCE(SUM(amount), 0) AS spend_paise,
			COUNT(*) AS tx_count
		FROM transactions
		WHERE type = 'debit'
		GROUP BY normalized_merchant
		ORDER BY spend_paise DESC, tx_count DESC
		LIMIT $1
	`, limitMerchants)
	if err != nil {
		return resp, fmt.Errorf("query top merchants: %w", err)
	}
	defer tRows.Close()

	for tRows.Next() {
		var tm model.TopMerchant
		if err := tRows.Scan(&tm.Merchant, &tm.SpendPaise, &tm.TxCount); err != nil {
			return resp, fmt.Errorf("scan top merchant: %w", err)
		}
		resp.TopMerchants = append(resp.TopMerchants, tm)
	}
	return resp, tRows.Err()
}

// ListCategories returns all configured categories.
func (s *PgStore) ListCategories(ctx context.Context) ([]model.Category, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, kind FROM categories ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()

	var cats []model.Category
	for rows.Next() {
		var c model.Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

// ResolveCategory finds a category by ID or case-insensitive name.
func (s *PgStore) ResolveCategory(ctx context.Context, id *int64, name string) (model.Category, error) {
	var c model.Category
	var err error
	if id != nil && *id > 0 {
		err = s.pool.QueryRow(ctx, `SELECT id, name, kind FROM categories WHERE id = $1`, *id).
			Scan(&c.ID, &c.Name, &c.Kind)
	} else if trimmed := strings.TrimSpace(name); trimmed != "" {
		err = s.pool.QueryRow(ctx, `SELECT id, name, kind FROM categories WHERE LOWER(name) = LOWER($1)`, trimmed).
			Scan(&c.ID, &c.Name, &c.Kind)
	} else {
		return c, fmt.Errorf("category_id or category is required")
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, fmt.Errorf("resolve category: %w", err)
	}
	return c, nil
}

// GetMerchantRules fetches cached category IDs for a slice of normalized merchant strings.
func (s *PgStore) GetMerchantRules(ctx context.Context, merchants []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(merchants) == 0 {
		return out, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT normalized_merchant, category_id
		FROM merchant_rules
		WHERE normalized_merchant = ANY($1)
	`, merchants)
	if err != nil {
		return nil, fmt.Errorf("get merchant rules: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var merchant string
		var catID int64
		if err := rows.Scan(&merchant, &catID); err != nil {
			return nil, fmt.Errorf("scan merchant rule: %w", err)
		}
		out[merchant] = catID
	}
	return out, rows.Err()
}

// UpsertMerchantRules inserts or updates merchant -> category rules.
func (s *PgStore) UpsertMerchantRules(ctx context.Context, rules []model.MerchantRule) error {
	if len(rules) == 0 {
		return nil
	}

	batch := &pgx.Batch{}
	for _, r := range rules {
		batch.Queue(`
			INSERT INTO merchant_rules (normalized_merchant, category_id, source, updated_at)
			VALUES ($1, $2, $3, NOW())
			ON CONFLICT (normalized_merchant) DO UPDATE
			SET category_id = EXCLUDED.category_id,
			    source = EXCLUDED.source,
			    updated_at = NOW()
		`, r.NormalizedMerchant, r.CategoryID, string(r.Source))
	}

	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()

	for range rules {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("upsert merchant rule: %w", err)
		}
	}
	return nil
}

// UpdateTransactionCategory updates a transaction's category and records the user's
// correction back into merchant_rules so future occurrences reuse it.
func (s *PgStore) UpdateTransactionCategory(ctx context.Context, txID int64, categoryID int64) (model.Transaction, error) {
	dbTx, err := s.pool.Begin(ctx)
	if err != nil {
		return model.Transaction{}, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = dbTx.Rollback(ctx) }()

	var updated model.Transaction
	var txType string
	err = dbTx.QueryRow(ctx, `
		UPDATE transactions
		SET category_id = $1
		WHERE id = $2
		RETURNING id, date, description, normalized_merchant, amount, type,
		          balance, category_id, statement_id, dedupe_hash, created_at
	`, categoryID, txID).Scan(
		&updated.ID,
		&updated.Date,
		&updated.Description,
		&updated.NormalizedMerchant,
		&updated.Amount,
		&txType,
		&updated.Balance,
		&updated.CategoryID,
		&updated.StatementID,
		&updated.DedupeHash,
		&updated.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Transaction{}, ErrNotFound
	}
	if err != nil {
		return model.Transaction{}, fmt.Errorf("update transaction category: %w", err)
	}
	updated.Type = model.TxType(txType)

	if err := dbTx.QueryRow(ctx, `SELECT name FROM categories WHERE id = $1`, categoryID).Scan(&updated.Category); err != nil {
		return model.Transaction{}, fmt.Errorf("lookup category name: %w", err)
	}

	if updated.NormalizedMerchant != "" {
		if _, err := dbTx.Exec(ctx, `
			INSERT INTO merchant_rules (normalized_merchant, category_id, source, updated_at)
			VALUES ($1, $2, 'user', NOW())
			ON CONFLICT (normalized_merchant) DO UPDATE
			SET category_id = EXCLUDED.category_id,
			    source = 'user',
			    updated_at = NOW()
		`, updated.NormalizedMerchant, categoryID); err != nil {
			return model.Transaction{}, fmt.Errorf("write back merchant rule: %w", err)
		}
	}

	if err := dbTx.Commit(ctx); err != nil {
		return model.Transaction{}, fmt.Errorf("commit tx: %w", err)
	}
	return updated, nil
}
