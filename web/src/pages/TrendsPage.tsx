import { useQuery } from '@tanstack/react-query'
import { trendsQuery } from '../api/client'
import { formatINR } from '../lib/format'

export function TrendsPage() {
  const query = useQuery(trendsQuery(12, 10))
  const data = query.data

  const maxMonthlyVal = Math.max(
    1,
    ...(data?.monthly.flatMap((m) => [m.income_paise, m.spend_paise]) ?? [1]),
  )
  const maxMerchantSpend = Math.max(
    1,
    ...(data?.top_merchants.map((m) => m.spend_paise) ?? [1]),
  )

  return (
    <main className="page-shell">
      <div className="page-header">
        <div>
          <h1 className="page-title">Trends & Top Merchants</h1>
          <p className="page-subtitle">
            Monthly income vs spend trajectory and top debit merchants across uploaded statements.
          </p>
        </div>
      </div>

      {query.isError && (
        <div className="status-banner error" role="alert">
          {query.error instanceof Error ? query.error.message : 'Failed to load trends'}
        </div>
      )}

      <div className="overview-grid">
        <section className="card" aria-labelledby="monthly-series-heading">
          <h2 id="monthly-series-heading" className="card-title">
            Monthly Series
          </h2>

          {query.isPending ? (
            <p className="page-subtitle">Loading monthly series…</p>
          ) : !data || data.monthly.length === 0 ? (
            <p className="page-subtitle">No monthly data yet.</p>
          ) : (
            <ul className="bar-list">
              {data.monthly.map((pt) => {
                const incPct = Math.round((pt.income_paise / maxMonthlyVal) * 100)
                const spPct = Math.round((pt.spend_paise / maxMonthlyVal) * 100)
                return (
                  <li key={pt.month} className="bar-row">
                    <div className="bar-meta">
                      <strong>
                        {pt.month} ({pt.tx_count} tx)
                      </strong>
                      <span className="tabular">
                        <span className="amount-credit">+{formatINR(pt.income_paise)}</span>
                        {' / '}
                        <span className="amount-debit">-{formatINR(pt.spend_paise)}</span>
                      </span>
                    </div>
                    <div className="bar-track" aria-hidden="true">
                      <div
                        className="bar-fill"
                        style={{ width: `${pt.income_paise > 0 ? Math.max(3, incPct) : 0}%` }}
                      />
                    </div>
                    <div className="bar-track" aria-hidden="true">
                      <div
                        className="bar-fill spend"
                        style={{ width: `${pt.spend_paise > 0 ? Math.max(3, spPct) : 0}%` }}
                      />
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </section>

        <section className="card" aria-labelledby="top-merchants-heading">
          <h2 id="top-merchants-heading" className="card-title">
            Top Merchants (by Spend)
          </h2>

          {query.isPending ? (
            <p className="page-subtitle">Loading merchants…</p>
          ) : !data || data.top_merchants.length === 0 ? (
            <p className="page-subtitle">No debit merchants recorded yet.</p>
          ) : (
            <ul className="bar-list">
              {data.top_merchants.map((tm) => {
                const pct = Math.round((tm.spend_paise / maxMerchantSpend) * 100)
                return (
                  <li key={tm.merchant} className="bar-row">
                    <div className="bar-meta">
                      <span>
                        <strong>{tm.merchant}</strong> ({tm.tx_count})
                      </span>
                      <span className="tabular">{formatINR(tm.spend_paise)}</span>
                    </div>
                    <div className="bar-track" aria-hidden="true">
                      <div className="bar-fill spend" style={{ width: `${Math.max(4, pct)}%` }} />
                    </div>
                  </li>
                )
              })}
            </ul>
          )}
        </section>
      </div>
    </main>
  )
}
