import { describe, expect, it } from 'vitest'
import { formatPrice, listingPrice } from './price'

describe('price', () => {
  it('formats decimal strings exactly, in the UI locale', () => {
    expect(formatPrice('1500.00', 'RUB', 'ru').replace(/\s/g, ' ')).toBe('1 500,00 ₽')
    expect(formatPrice('0.10', 'EUR', 'en')).toBe('€0.10')
    // A float would lose this; the string keeps it.
    expect(formatPrice('12345678901234.55', 'USD', 'en')).toBe('$12,345,678,901,234.55')
    expect(formatPrice('1500', 'JPY', 'en')).toBe('¥1,500')
  })

  it('shows free listings as free', () => {
    expect(listingPrice({ price_type: 'free', price_amount: null, currency: null }, 'en', 'Free')).toBe('Free')
    expect(listingPrice({ price_type: 'negotiable', price_amount: '10.00', currency: 'EUR' }, 'en', 'Free')).toBe('€10.00')
  })
})
