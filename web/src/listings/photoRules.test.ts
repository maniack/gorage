import { describe, expect, it } from 'vitest'
import { move, photoProblem } from './photoRules'

describe('photo rules', () => {
  it('accepts JPEG, PNG and WebP up to 10 MiB', () => {
    expect(photoProblem({ type: 'image/jpeg', size: 1000 })).toBeNull()
    expect(photoProblem({ type: 'image/heic', size: 1000 })).toBe('type')
    expect(photoProblem({ type: 'image/png', size: 11 * 1024 * 1024 })).toBe('size')
  })

  it('moves items within bounds', () => {
    expect(move([1, 2, 3], 2, -1)).toEqual([1, 3, 2])
    expect(move([1, 2, 3], 0, 1)).toEqual([2, 1, 3])
    expect(move([1, 2, 3], 0, -1)).toEqual([1, 2, 3])
  })
})
