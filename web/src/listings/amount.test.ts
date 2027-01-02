import { describe, expect, it } from 'vitest'
import { isAmount, normalizeAmount } from './amount'

describe('amount', () => {
  it.each([
    ['3,14', '3.14'],
    ['3,5', '3.5'],
    [' 9.99 ', '9.99'],
    ['1500', '1500'],
    ['0.1234', '0.1234'],
  ])('accepts %j as %s', (typed, sent) => {
    expect(normalizeAmount(typed)).toBe(sent)
    expect(isAmount(typed)).toBe(true)
  })

  // "1,500" must never quietly become one and a half.
  it.each(['', '0', '0,00', '3,', ',5', '1,500', '1,500.00', '1.500,00', '1,2,3', '-3,14', '1.23456', 'abc'])('rejects %j', (typed) => {
    expect(isAmount(typed)).toBe(false)
  })
})
