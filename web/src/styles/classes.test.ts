import { expect, test } from 'vitest'

// Vuetify 4 dropped these classes, and an unknown class fails silently: the
// headings fall back to the browser's own size.
test('no typography classes of Vuetify 3', () => {
  const files = import.meta.glob('../**/*.vue', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
  expect(Object.keys(files).length).toBeGreaterThan(40)
  const old = /\btext-(h[1-6]|subtitle-[12]|body-[12]|caption|overline|button)\b/
  expect(Object.keys(files).filter((f) => old.test(files[f]))).toEqual([])
})
