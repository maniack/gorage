import { describe, expect, it } from 'vitest'
import { CURRENCY_CODES, POPULAR, currencyLabel, currencyOptions } from './currencies'

describe('currencies', () => {
  it('offers exactly the backend list', () => {
    const { popular, all } = currencyOptions('en')
    expect(all.map((c) => c.code).sort()).toEqual([...CURRENCY_CODES].sort())
    expect(popular.map((c) => c.code)).toEqual(POPULAR)
    expect(CURRENCY_CODES).not.toContain('XXX')
  })

  it('labels currencies in the UI language', () => {
    expect(currencyLabel('EUR', 'en')).toBe('EUR — Euro')
    expect(currencyLabel('EUR', 'ru')).toBe('EUR — евро')
  })
})
