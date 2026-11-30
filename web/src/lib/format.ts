const inrWholeFormatter = new Intl.NumberFormat('en-IN', {
  minimumIntegerDigits: 1,
  maximumFractionDigits: 0,
})

/**
 * Formats integer paise into Indian Rupee notation (e.g. 123456 -> "₹1,234.56")
 * using exact integer division/modulo without floating-point rounding drift.
 */
export function formatINR(paise: number): string {
  const sign = paise < 0 ? '-' : ''
  const abs = Math.abs(Math.trunc(paise))
  const rupees = Math.floor(abs / 100)
  const remainder = abs % 100
  return `${sign}₹${inrWholeFormatter.format(rupees)}.${String(remainder).padStart(2, '0')}`
}

export function formatShortDate(isoDate: string): string {
  const d = new Date(isoDate)
  if (Number.isNaN(d.getTime())) return isoDate
  return new Intl.DateTimeFormat('en-IN', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
  }).format(d)
}

export function currentMonthISO(): string {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  return `${y}-${m}`
}
