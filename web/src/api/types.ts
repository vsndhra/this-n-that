export type TxType = 'debit' | 'credit'

export interface Category {
  id: number
  name: string
  kind: 'expense' | 'income' | 'transfer'
}

export interface Statement {
  id: number
  file_hash: string
  bank: string
  format: 'csv' | 'pdf'
  period: string
  filename: string
  uploaded_at: string
}

export interface Transaction {
  id: number
  date: string
  description: string
  normalized_merchant: string
  amount: number // integer paise
  type: TxType
  balance: number // integer paise
  category_id?: number
  category?: string
  statement_id: number
  dedupe_hash: string
  created_at: string
}

export interface CategoryTotal {
  category_id: number
  category_name: string
  kind: string
  debit_paise: number
  credit_paise: number
  tx_count: number
}

export interface MonthlySummary {
  month: string
  income_paise: number
  spend_paise: number
  net_paise: number
  by_category: CategoryTotal[]
}

export interface MonthlySeriesPoint {
  month: string
  income_paise: number
  spend_paise: number
  net_paise: number
  tx_count: number
}

export interface TopMerchant {
  merchant: string
  spend_paise: number
  tx_count: number
}

export interface TrendsResponse {
  monthly: MonthlySeriesPoint[]
  top_merchants: TopMerchant[]
}

export interface UploadStatementResponse {
  statement: Statement
  inserted_count: number
  duplicate_count: number
  existing_file: boolean
  used_llm_fallback: boolean
  categorization: {
    RuleHits: number
    LLMClassified: number
    LLMBatches: number
    Uncategorized: number
  }
}

export interface TransactionFilters {
  from?: string
  to?: string
  category?: string
}
