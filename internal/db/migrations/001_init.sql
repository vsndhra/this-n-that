-- 001_init.sql: Initial schema for Indian bank statement analyzer
-- All monetary values are stored in integer paise (BIGINT), never floats.

CREATE TABLE IF NOT EXISTS categories (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    kind       TEXT NOT NULL CHECK (kind IN ('expense', 'income', 'transfer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO categories (name, kind) VALUES
    ('Food & Dining', 'expense'),
    ('Groceries', 'expense'),
    ('Transport', 'expense'),
    ('Shopping', 'expense'),
    ('Utilities & Bills', 'expense'),
    ('Rent & Housing', 'expense'),
    ('Entertainment', 'expense'),
    ('Health & Medical', 'expense'),
    ('Travel', 'expense'),
    ('Subscriptions', 'expense'),
    ('Education', 'expense'),
    ('Investments & Savings', 'transfer'),
    ('Transfers', 'transfer'),
    ('Fees & Charges', 'expense'),
    ('Salary & Income', 'income'),
    ('Refunds & Cashback', 'income'),
    ('Uncategorized', 'expense')
ON CONFLICT (name) DO NOTHING;

CREATE TABLE IF NOT EXISTS statements (
    id          BIGSERIAL PRIMARY KEY,
    file_hash   TEXT NOT NULL UNIQUE,
    bank        TEXT NOT NULL,
    format      TEXT NOT NULL CHECK (format IN ('csv', 'pdf')),
    period      TEXT NOT NULL DEFAULT '',
    filename    TEXT NOT NULL DEFAULT '',
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS merchant_rules (
    id                  BIGSERIAL PRIMARY KEY,
    normalized_merchant TEXT NOT NULL UNIQUE,
    category_id         BIGINT NOT NULL REFERENCES categories(id),
    source              TEXT NOT NULL CHECK (source IN ('rule', 'llm', 'user')),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS transactions (
    id                  BIGSERIAL PRIMARY KEY,
    date                DATE NOT NULL,
    description         TEXT NOT NULL,
    normalized_merchant TEXT NOT NULL,
    amount              BIGINT NOT NULL CHECK (amount >= 0),
    type                TEXT NOT NULL CHECK (type IN ('debit', 'credit')),
    balance             BIGINT NOT NULL,
    category_id         BIGINT REFERENCES categories(id),
    statement_id        BIGINT NOT NULL REFERENCES statements(id) ON DELETE CASCADE,
    dedupe_hash         TEXT NOT NULL UNIQUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_transactions_date ON transactions(date DESC);
CREATE INDEX IF NOT EXISTS idx_transactions_category ON transactions(category_id);
CREATE INDEX IF NOT EXISTS idx_transactions_statement ON transactions(statement_id);
CREATE INDEX IF NOT EXISTS idx_transactions_merchant ON transactions(normalized_merchant);
