import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { monthlySummaryQuery } from '../api/client'
import { UploadStatementCard } from '../components/UploadStatementCard'
import { currentMonthISO, formatINR } from '../lib/format'

export function OverviewPage() {
  const monthId = useId()
  const [month, setMonth] = useState(currentMonthISO)

  const summaryQuery = useQuery(monthlySummaryQuery(month))
  const summary = summaryQuery.data

  const maxCategoryDebit = Math.max(
    1,
    ...(summary?.by_category.map((c) => c.debit_paise) ?? [1]),
  )

  return (
    <main className="page-shell">
      <div className="page-header">
        <div>
          <h1 className="page-title">Monthly Overview</h1>
          <p className="page-subtitle">
            Income vs spend and category totals stored in exact integer paise.
          </p>
        </div>

        <div className="field">
          <label htmlFor={monthId}>Summary month</label>
          <input
            id={monthId}
            type="month"
            value={month}
            onChange={(e) => {
              if (e.target.value) setMonth(e.target.value)
            }}
          />
        </div>
      </div>

      {summaryQuery.isError && (
        <div className="status-banner error" role="alert">
          {summaryQuery.error instanceof Error
            ? summaryQuery.error.message
            : 'Unable to load monthly summary. Is the Go API running on :8080?'}
        </div>
      )}

      <section className="kpi-grid" aria-label="Monthly totals">
        <article className="kpi-card">
          <p className="kpi-label">Income</p>
          <p className="kpi-value income tabular">
            {summary ? formatINR(summary.income_paise) : '—'}
          </p>
        </article>
        <article className="kpi-card">
          <p className="kpi-label">Spend</p>
          <p className="kpi-value spend tabular">
            {summary ? formatINR(summary.spend_paise) : '—'}
          </p>
        </article>
        <article className="kpi-card">
          <p className="kpi-label">Net Cashflow</p>
          <p className="kpi-value tabular">
            {summary ? formatINR(summary.net_paise) : '—'}
          </p>
        </article>
      </section>

      <div className="overview-grid">
        <section className="card" aria-labelledby="cat-breakdown-heading">
          <h2 id="cat-breakdown-heading" className="card-title">
            Spend by Category ({month})
          </h2>

          {summaryQuery.isPending ? (
            <p className="page-subtitle">Loading category totals…</p>
          ) : !summary || summary.by_category.length === 0 ? (
            <p className="page-subtitle">
              No transactions recorded for {month}. Upload a statement to get started.
            </p>
          ) : (
            <ul className="bar-list">
              {summary.by_category.map((cat) => {
                const widthPct = Math.round((cat.debit_paise / maxCategoryDebit) * 100)
                return (
                  <li key={`${cat.category_id}-${cat.category_name}`} className="bar-row">
                    <div className="bar-meta">
                      <span>
                        <strong>{cat.category_name}</strong> ({cat.tx_count})
                      </span>
                      <span className="tabular">
                        {cat.debit_paise > 0
                          ? formatINR(cat.debit_paise)
                          : `+${formatINR(cat.credit_paise)}`}
                      </span>
                    </div>
                    <div className="bar-track" aria-hidden="true">
                      <div
                        className="bar-fill spend"
                        style={{ width: `${cat.debit_paise > 0 ? Math.max(4, widthPct) : 0}%` }}
                      />
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </section>

        <UploadStatementCard />
      </div>
    </main>
  )
}
