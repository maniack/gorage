import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { RECONNECTED, useLiveStore } from '../stores/live'

beforeEach(() => {
  vi.useFakeTimers()
  setActivePinia(createPinia())
})
afterEach(() => {
  useLiveStore().stop()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('announces only a connection that came back', async () => {
  const open: ReadableStreamDefaultController[] = []
  let up = true
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => {
      if (!up) throw new TypeError('network')
      return new Response(new ReadableStream({ start: (c) => void open.push(c) }))
    }),
  )
  const live = useLiveStore()
  const back = vi.fn()
  live.on(RECONNECTED, back)
  live.start('token')
  await vi.advanceTimersByTimeAsync(0)
  expect(live.connected).toBe(true)
  expect(back).not.toHaveBeenCalled()

  up = false
  open[0]!.close()
  await vi.advanceTimersByTimeAsync(5000)
  expect(live.connected).toBe(false)
  expect(back).not.toHaveBeenCalled()

  up = true
  await vi.advanceTimersByTimeAsync(10_000)
  expect(live.connected).toBe(true)
  expect(back).toHaveBeenCalledTimes(1)
})
