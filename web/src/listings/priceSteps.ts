import type { Listing } from '../api/types'

// A price and the time it held. x and y are for drawing only, 0..1 from the
// top left; the text always comes from the decimal string.
export interface PriceStep {
  price_type: Listing['price_type']
  price_amount: string | null
  currency: string | null
  from: string
  to: string | null // null: the current price
  value: number
  x0: number
  x1: number
  y: number
}

// A draft that never was published shows its own dates, to its seller only.
export const shownSince = (l: Listing) => l.published_at ?? l.created_at

// priceSteps lays the listing's prices out in time, or returns [] when a line
// would mislead: nothing has changed, or the prices are in several currencies.
export function priceSteps(l: Listing, now = new Date()): PriceStep[] {
  const past = l.price_history ?? []
  const prices = [...past, { price_type: l.price_type, price_amount: l.price_amount, currency: l.currency, replaced_at: null }]
  if (!past.length || new Set(prices.map((p) => p.currency).filter(Boolean)).size > 1) return []
  const start = Date.parse(shownSince(l))
  // The price of a closed listing no longer lasts.
  const open = l.status === 'active' || l.status === 'reserved'
  const end = Math.max(open ? now.getTime() : Date.parse(l.updated_at), Date.parse(past.at(-1)!.replaced_at))
  const x = (iso: string) => (end > start ? Math.min(1, Math.max(0, (Date.parse(iso) - start) / (end - start))) : 0)
  const values = prices.map((p) => Number(p.price_amount ?? 0)) // free is zero
  const max = Math.max(...values)
  const range = max - Math.min(...values)
  return prices.map((p, i) => {
    const from = i ? past[i - 1]!.replaced_at : shownSince(l)
    return {
      price_type: p.price_type,
      price_amount: p.price_amount,
      currency: p.currency,
      from,
      to: p.replaced_at,
      value: values[i]!,
      x0: x(from),
      x1: p.replaced_at ? x(p.replaced_at) : 1,
      y: range ? (max - values[i]!) / range : 0.5,
    }
  })
}

// change is how the price differs from the first one, "−20%"; empty if the
// first one was free or nothing is left of the difference.
export function change(steps: PriceStep[], locale: string): string {
  const first = steps[0]?.value
  if (!first) return ''
  const part = steps.at(-1)!.value / first - 1
  return part ? new Intl.NumberFormat(locale, { style: 'percent', maximumFractionDigits: 0, signDisplay: 'exceptZero' }).format(part) : ''
}
