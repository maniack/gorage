import { describe, expect, it } from 'vitest'
import { formatShort } from './format'

describe('formatShort', () => {
  const now = new Date(2026, 11, 29, 18, 0)
  it.each([
    ['today', new Date(2026, 11, 29, 9, 5), '09:05'],
    ['yesterday', new Date(2026, 11, 28, 23, 59), '28 Dec'],
    ['another year', new Date(2025, 11, 29, 9, 5), '29 Dec 2025'],
  ])('%s', (_, d, want) => expect(formatShort(d.toISOString(), 'en-GB', now)).toBe(want))
})
