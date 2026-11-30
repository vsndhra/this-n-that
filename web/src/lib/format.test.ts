import { describe, expect, it } from 'vitest'
import { formatINR } from './format'

describe('formatINR', () => {
  it('formats paise into Indian numbering system cleanly', () => {
    expect(formatINR(0)).toBe('₹0.00')
    expect(formatINR(48550)).toBe('₹485.50')
    expect(formatINR(12500000)).toBe('₹1,25,000.00')
    expect(formatINR(-25075)).toBe('-₹250.75')
  })
})
