import { useId, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getSortedRowModel,
  type SortingState,
  useReactTable,
} from '@tanstack/react-table'
import {
  categoriesQuery,
  transactionsQuery,
  updateTransactionCategory,
} from '../api/client'
import type { Transaction, TransactionFilters } from '../api/types'
import { formatINR, formatShortDate } from '../lib/format'

const columnHelper = createColumnHelper<Transaction>()

export function TransactionsPage() {
  const queryClient = useQueryClient()
  const filterId = useId()

  const [draftFrom, setDraftFrom] = useState('')
  const [draftTo, setDraftTo] = useState('')
  const [draftCategory, setDraftCategory] = useState('')
  const [appliedFilters, setAppliedFilters] = useState<TransactionFilters>({})
  const [globalFilter, setGlobalFilter] = useState('')
  const [sorting, setSorting] = useState<SortingState>([{ id: 'date', desc: true }])
  const [statusMessage, setStatusMessage] = useState<string | null>(null)

  const catsQ = useQuery(categoriesQuery())
  const txQ = useQuery(transactionsQuery(appliedFilters))

  const patchMutation = useMutation({
    mutationFn: updateTransactionCategory,
    onSuccess: async (res) => {
      setStatusMessage(
        `Updated "${res.transaction.normalized_merchant}" to ${res.transaction.category}` +
          (res.rule_updated ? ' (saved to merchant_rules)' : ''),
      )
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['transactions'] }),
        queryClient.invalidateQueries({ queryKey: ['analytics'] }),
      ])
    },
  })

  const categories = catsQ.data ?? []

  const columns = useMemo(
    () => [
      columnHelper.accessor('date', {
        header: 'Date',
        cell: (info) => (
          <span className="tabular">{formatShortDate(info.getValue())}</span>
        ),
      }),
      columnHelper.accessor('normalized_merchant', {
        header: 'Merchant',
        cell: (info) => <strong>{info.getValue()}</strong>,
      }),
      columnHelper.accessor('description', {
        header: 'Narration',
        enableSorting: false,
        cell: (info) => (
          <span className="tx-desc" title={info.getValue()}>
            {info.getValue()}
          </span>
        ),
      }),
      columnHelper.accessor('amount', {
        header: 'Amount',
        cell: (info) => {
          const row = info.row.original
          const isCredit = row.type === 'credit'
          return (
            <span className={`tabular ${isCredit ? 'amount-credit' : 'amount-debit'}`}>
              {isCredit ? '+' : '-'}
              {formatINR(info.getValue())}
            </span>
          )
        },
      }),
      columnHelper.accessor('balance', {
        header: 'Balance',
        cell: (info) => <span className="tabular">{formatINR(info.getValue())}</span>,
      }),
      columnHelper.accessor('category_id', {
        header: 'Category',
        cell: (info) => {
          const row = info.row.original
          const selectId = `cat-${row.id}`
          return (
            <div>
              <label className="visually-hidden" htmlFor={selectId}>
                Category for {row.normalized_merchant}
              </label>
              <select
                id={selectId}
                className="cat-select"
                value={row.category_id ?? ''}
                disabled={patchMutation.isPending}
                onChange={(e) => {
                  const nextId = Number(e.target.value)
                  if (Number.isFinite(nextId) && nextId > 0) {
                    patchMutation.mutate({ id: row.id, categoryId: nextId })
                  }
                }}
              >
                {categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
          )
        },
      }),
    ],
    [categories, patchMutation],
  )

  const table = useReactTable({
    data: txQ.data ?? [],
    columns,
    state: { sorting, globalFilter },
    onSortingChange: setSorting,
    onGlobalFilterChange: setGlobalFilter,
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
  })

  const handleFilterSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    setAppliedFilters({
      from: draftFrom || undefined,
      to: draftTo || undefined,
      category: draftCategory || undefined,
    })
  }

  const handleResetFilters = () => {
    setDraftFrom('')
    setDraftTo('')
    setDraftCategory('')
    setGlobalFilter('')
    setAppliedFilters({})
  }

  return (
    <main className="page-shell">
      <div className="page-header">
        <div>
          <h1 className="page-title">Transactions</h1>
          <p className="page-subtitle">
            Filter by date or category, sort columns, and recategorize merchants to update rules.
          </p>
        </div>
      </div>

      <section className="card" aria-labelledby={`${filterId}-heading`}>
        <h2 id={`${filterId}-heading`} className="visually-hidden">
          Filter transactions
        </h2>
        <search>
          <form className="filter-form" onSubmit={handleFilterSubmit}>
            <div className="field">
              <label htmlFor={`${filterId}-from`}>From date</label>
              <input
                id={`${filterId}-from`}
                name="from"
                type="date"
                value={draftFrom}
                onChange={(e) => setDraftFrom(e.target.value)}
              />
            </div>

            <div className="field">
              <label htmlFor={`${filterId}-to`}>To date</label>
              <input
                id={`${filterId}-to`}
                name="to"
                type="date"
                value={draftTo}
                onChange={(e) => setDraftTo(e.target.value)}
              />
            </div>

            <div className="field">
              <label htmlFor={`${filterId}-cat`}>Category</label>
              <select
                id={`${filterId}-cat`}
                name="category"
                value={draftCategory}
                onChange={(e) => setDraftCategory(e.target.value)}
              >
                <option value="">All categories</option>
                {categories.map((c) => (
                  <option key={c.id} value={c.name}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>

            <div className="field">
              <label htmlFor={`${filterId}-search`}>Quick merchant filter</label>
              <input
                id={`${filterId}-search`}
                name="q"
                type="search"
                autoCorrect="off"
                autoCapitalize="none"
                spellCheck={false}
                placeholder="e.g. Swiggy"
                value={globalFilter}
                onChange={(e) => setGlobalFilter(e.target.value)}
              />
            </div>

            <div className="filter-actions">
              <button className="btn btn-primary" type="submit">
                Apply
              </button>
              <button className="btn" type="button" onClick={handleResetFilters}>
                Reset
              </button>
            </div>
          </form>
        </search>
      </section>

      <div role="status" aria-live="polite">
        {statusMessage && <p className="status-banner success">{statusMessage}</p>}
        {patchMutation.isError && (
          <p className="status-banner error">
            {patchMutation.error instanceof Error
              ? patchMutation.error.message
              : 'Failed to update category'}
          </p>
        )}
      </div>

      {txQ.isError && (
        <div className="status-banner error" role="alert">
          {txQ.error instanceof Error ? txQ.error.message : 'Failed to load transactions'}
        </div>
      )}

      <div
        tabIndex={0}
        role="region"
        aria-labelledby="tx-table-caption"
        className="table-wrapper"
      >
        <table
          className="tx-table"
          style={
            {
              '--label-1': '"Date"',
              '--label-2': '"Merchant"',
              '--label-3': '"Narration"',
              '--label-4': '"Amount"',
              '--label-5': '"Balance"',
              '--label-6': '"Category"',
            } as React.CSSProperties
          }
        >
          <caption id="tx-table-caption">
            {txQ.isPending
              ? 'Loading transactions…'
              : `Showing ${table.getRowModel().rows.length} transactions`}
          </caption>
          <thead>
            {table.getHeaderGroups().map((hg) => (
              <tr key={hg.id}>
                {hg.headers.map((header) => {
                  const canSort = header.column.getCanSort()
                  const sorted = header.column.getIsSorted()
                  return (
                    <th key={header.id} scope="col">
                      {header.isPlaceholder ? null : canSort ? (
                        <button
                          type="button"
                          className="sort-btn"
                          onClick={header.column.getToggleSortingHandler()}
                        >
                          {flexRender(
                            header.column.columnDef.header,
                            header.getContext(),
                          )}
                          <span aria-hidden="true">
                            {sorted === 'asc' ? '↑' : sorted === 'desc' ? '↓' : '↕'}
                          </span>
                        </button>
                      ) : (
                        flexRender(header.column.columnDef.header, header.getContext())
                      )}
                    </th>
                  )
                })}
              </tr>
            ))}
          </thead>
          <tbody>
            {table.getRowModel().rows.length === 0 ? (
              <tr>
                <td colSpan={6}>
                  {txQ.isPending
                    ? 'Fetching transactions…'
                    : 'No transactions match these filters.'}
                </td>
              </tr>
            ) : (
              table.getRowModel().rows.map((row) => (
                <tr key={row.id}>
                  {row.getVisibleCells().map((cell) => (
                    <td key={cell.id}>
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </td>
                  ))}
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </main>
  )
}
