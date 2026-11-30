# Ledger — Bank Statement Analyzer (Go + Postgres + chi + pgx)

Deterministic Indian bank statement ingestion, deduplication, privacy-safe Gemini categorization, and SQL analytics API.

## Architecture

- **Pipeline**: Upload (`POST /statements`) → detect format (CSV vs PDF) → parse deterministically (`encoding/csv` or `pdftotext -layout` + per-bank parser) → normalize merchant strings & check `merchant_rules` → batch unseen cleaned merchants (50–100) to Gemini → dedupe & insert into Postgres (`ON CONFLICT (dedupe_hash) DO NOTHING`) → query analytics.
- **Money**: Stored strictly as `BIGINT` integer paise (`internal/money/paise.go`), never floats.
- **Deduplication**: `SHA-256(date | amount | collapsed_description | running_balance)` ensures overlapping statements never double-count.
- **Privacy**: Only cleaned merchant strings (e.g., `Swiggy`, `Zepto`) are sent to Gemini—never account numbers, VPAs, IFSC codes, balances, or user names.

## Prerequisites

- Go 1.24+
- PostgreSQL 14+
- `pdftotext` (Poppler: `brew install poppler`) for PDF statements

## Quick Start

```bash
createdb ledger
export DATABASE_URL="postgres://postgres:postgres@localhost:5432/ledger?sslmode=disable"
export GEMINI_API_KEY="your-key-here" # optional; without it, unseen merchants default to Uncategorized
go run ./cmd/server
```

The server applies `internal/db/migrations/001_init.sql` automatically on startup.

### TanStack Web UI (`web/`)

Built with React, Vite, TypeScript, TanStack Router, TanStack Query, and TanStack Table:

```bash
cd web
npm install
npm run dev
```

Vite dev server runs on `http://localhost:5173` and proxies `/api/*` requests to `http://localhost:8080`.

## Endpoints

- `POST /statements` — multipart upload (`file`, optional `password`, optional `bank`: `hdfc|icici|sbi`)
- `GET /transactions?from=YYYY-MM-DD&to=YYYY-MM-DD&category=Groceries`
- `GET /analytics/summary?month=YYYY-MM`
- `GET /analytics/trends`
- `PATCH /transactions/{id}` — body `{"category":"Groceries"}` or `{"category_id":2}` (updates `merchant_rules`)
- `GET /categories`
- `GET /health`
