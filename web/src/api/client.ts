import { queryOptions } from '@tanstack/react-query'
import type {
  Category,
  MonthlySummary,
  Transaction,
  TransactionFilters,
  TrendsResponse,
  UploadStatementResponse,
} from './types'

const API_BASE = import.meta.env.VITE_API_BASE ?? '/api'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, init)
  const text = await res.text()
  let parsed: unknown = null
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = null
    }
  }
  if (!res.ok) {
    const errMsg =
      parsed && typeof parsed === 'object' && 'error' in parsed && typeof parsed.error === 'string'
        ? parsed.error
        : `Request failed with status ${res.status}`
    throw new ApiError(res.status, errMsg)
  }
  return parsed as T
}

export const categoriesQuery = () =>
  queryOptions({
    queryKey: ['categories'],
    queryFn: async () => {
      const data = await requestJSON<{ categories: Category[] }>('/categories')
      return data.categories ?? []
    },
    staleTime: 5 * 60_000,
  })

export const transactionsQuery = (filters: TransactionFilters) =>
  queryOptions({
    queryKey: ['transactions', filters],
    queryFn: async () => {
      const params = new URLSearchParams()
      if (filters.from) params.set('from', filters.from)
      if (filters.to) params.set('to', filters.to)
      if (filters.category) params.set('category', filters.category)
      const qs = params.toString()
      const data = await requestJSON<{ transactions: Transaction[]; count: number }>(
        `/transactions${qs ? `?${qs}` : ''}`,
      )
      return data.transactions ?? []
    },
  })

export const monthlySummaryQuery = (month: string) =>
  queryOptions({
    queryKey: ['analytics', 'summary', month],
    queryFn: () =>
      requestJSON<MonthlySummary>(`/analytics/summary?month=${encodeURIComponent(month)}`),
  })

export const trendsQuery = (months = 12, merchants = 10) =>
  queryOptions({
    queryKey: ['analytics', 'trends', months, merchants],
    queryFn: () => requestJSON<TrendsResponse>(`/analytics/trends?months=${months}&merchants=${merchants}`),
  })

export async function uploadStatement(input: {
  file: File
  bank?: string
  password?: string
}): Promise<UploadStatementResponse> {
  const form = new FormData()
  form.append('file', input.file)
  if (input.bank) form.append('bank', input.bank)
  if (input.password) form.append('password', input.password)

  return requestJSON<UploadStatementResponse>('/statements', {
    method: 'POST',
    body: form,
  })
}

export async function updateTransactionCategory(input: {
  id: number
  categoryId: number
}): Promise<{ transaction: Transaction; rule_updated: boolean }> {
  return requestJSON<{ transaction: Transaction; rule_updated: boolean }>(
    `/transactions/${input.id}`,
    {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ category_id: input.categoryId }),
    },
  )
}
