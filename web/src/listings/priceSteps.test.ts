import { describe, expect, it } from 'vitest'
import { fakeListing } from '../test/fakeApi'
import { change, priceSteps } from './priceSteps'

const past = (price_amount: string, day: number) => ({ price_type: 'fixed' as const, price_amount, currency: 'RUB', replaced_at: `2026-12-${String(day).padStart(2, '0')}T00:00:00Z` })
const now = new Date('2026-12-11T00:00:00Z')

describe('priceSteps', () => {
  it('holds each price until the next one', () => {
    const steps = priceSteps(fakeListing(1, { price_amount: '1000', price_history: [past('2000', 3), past('1500', 6)] }), now)
    expect(steps.map((s) => [s.x0, s.x1, s.y])).toEqual([[0, 0.2, 0], [0.2, 0.5, 0.5], [0.5, 1, 1]])
    expect(change(steps, 'en')).toBe('-50%')
  })

  it('starts when the listing was published, not created', () => {
    const steps = priceSteps(fakeListing(1, { published_at: '2026-12-05T00:00:00Z', price_history: [past('2000', 8)] }), now)
    expect([steps[0]!.from, steps[0]!.x1]).toEqual(['2026-12-05T00:00:00Z', 0.5])
  })

  it('ends a sold listing when it closed, not today', () => {
    const l = fakeListing(1, { status: 'sold', updated_at: '2026-12-05T00:00:00Z', price_history: [past('2000', 3)] })
    expect(priceSteps(l, now)[0]!.x1).toBe(0.5)
  })

  it('draws a free item at zero, without a percentage from it', () => {
    const steps = priceSteps(fakeListing(1, { price_history: [{ ...past('1', 3), price_type: 'free', price_amount: null, currency: null }] }), now)
    expect(steps.map((s) => s.y)).toEqual([1, 0])
    expect(change(steps, 'en')).toBe('')
  })

  it('has nothing to draw without changes or in several currencies', () => {
    expect(priceSteps(fakeListing(1), now)).toEqual([])
    expect(priceSteps(fakeListing(1, { price_history: [{ ...past('20', 3), currency: 'EUR' }] }), now)).toEqual([])
  })
})
