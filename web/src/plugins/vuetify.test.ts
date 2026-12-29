import { describe, expect, it } from 'vitest'
import { vuetify } from './vuetify'

// WCAG 2 contrast ratio of two #rrggbb colours.
function contrast(a: string, b: string): number {
  const lum = (hex: string) => {
    const [r, g, bl] = [1, 3, 5]
      .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
      .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
    return 0.2126 * r! + 0.7152 * g! + 0.0722 * bl!
  }
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x)
  return (hi! + 0.05) / (lo! + 0.05)
}

describe('theme', () => {
  it.each(['light', 'dark'])('%s: the brand colour is readable as a button and as text', (name) => {
    const c = vuetify.theme.computedThemes.value[name]!.colors
    expect(contrast(String(c.primary), String(c['on-primary']))).toBeGreaterThanOrEqual(4.5)
    expect(contrast(String(c.primary), String(c.surface))).toBeGreaterThanOrEqual(4.5)
  })
})
