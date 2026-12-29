import { afterEach, beforeEach, expect, it, vi } from 'vitest'

beforeEach(() => {
  vi.useFakeTimers()
  vi.resetModules()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('keeps early events until Faro is there', async () => {
  const { track } = await import('./rum')
  track('signin_shown', { where: 'browser' })
  track('signin_widget_loaded')
  const pushEvent = vi.fn()
  vi.stubGlobal('faro', { api: { pushEvent } })
  await vi.advanceTimersByTimeAsync(600)
  track('signin_ok', { method: 'widget' })
  expect(pushEvent.mock.calls).toEqual([
    ['signin_shown', { where: 'browser' }],
    ['signin_widget_loaded', {}],
    ['signin_ok', { method: 'widget' }],
  ])
  expect(vi.getTimerCount()).toBe(0)
})

it('gives up quietly without Faro', async () => {
  const { track } = await import('./rum')
  track('signin_shown')
  await vi.advanceTimersByTimeAsync(31_000)
  expect(vi.getTimerCount()).toBe(0)
})

it('survives a broken Faro', async () => {
  const { track } = await import('./rum')
  vi.stubGlobal('faro', { api: { pushEvent: () => { throw new Error('x') } } })
  expect(() => track('signin_ok')).not.toThrow()
})
