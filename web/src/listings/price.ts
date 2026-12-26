import type { Listing } from '../api/types'

// formatPrice renders the decimal string from the API without turning it
// into a float: Intl formats numeric strings exactly.
export function formatPrice(amount: string, currency: string, locale: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency, maximumFractionDigits: 4 }).format(amount as unknown as number) // Intl.NumberFormat v3 formats numeric strings exactly; TS's lib lacks the overload
  } catch {
    return `${amount} ${currency}`
  }
}

// formatApprox renders a converted amount: whole units from 100 up, since
// more digits would pretend to a precision an estimate does not have.
export function formatApprox(amount: number, currency: string, locale: string): string {
  const digits = amount >= 100 ? { maximumFractionDigits: 0, minimumFractionDigits: 0 } : {}
  return '≈ ' + new Intl.NumberFormat(locale, { style: 'currency', currency, ...digits }).format(amount)
}

export function listingPrice(l: Pick<Listing, 'price_type' | 'price_amount' | 'currency'>, locale: string, free: string): string {
  if (l.price_type === 'free' || !l.price_amount || !l.currency) return free
  return formatPrice(l.price_amount, l.currency, locale)
}
