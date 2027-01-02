import { minorUnits } from '../currencies'

// Phones show the decimal separator of their own region on the numeric
// keypad, often a comma and no point; the API takes only a point.
//
// A comma counts only before as many digits as the currency's cents have:
// "1,500" euros are more likely fifteen hundred than one and a half, so they
// stay as typed and fail validation. Dinars have three digits, and on such a
// keypad there is no other way to type them.
export function normalizeAmount(v: string, currency: string | null | undefined): string {
  const [, whole, cents] = /^(\d+),(\d+)$/.exec(v.trim()) ?? []
  return whole && cents && cents.length <= Math.max(2, minorUnits(currency)) ? `${whole}.${cents}` : v.trim()
}

// isAmount: a positive decimal the API accepts as a price.
export function isAmount(v: string, currency: string | null | undefined): boolean {
  const n = normalizeAmount(v, currency)
  return /^\d+(\.\d{1,4})?$/.test(n) && Number(n) > 0
}
