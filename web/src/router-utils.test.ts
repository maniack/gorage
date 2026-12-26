import { describe, expect, it } from 'vitest'
import { safeRedirect } from './router-utils'

describe('safeRedirect', () => {
  it.each([
    ['/listings/1', '/listings/1'],
    ['/join/ABC?x=1', '/join/ABC?x=1'],
    ['//evil.example', '/'],
    ['/\\evil.example', '/'],
    ['https://evil.example', '/'],
    ['javascript:alert(1)', '/'],
    [undefined, '/'],
    [['/a'], '/'],
  ])('%j → %s', (input, want) => {
    expect(safeRedirect(input)).toBe(want)
  })
})
