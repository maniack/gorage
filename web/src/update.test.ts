import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { entryScript, watchUpdates } from './update'

const index = (hash: string) => `<!doctype html><script type="module" crossorigin src="/assets/index-${hash}.js"></script>`
let stop = () => {}
const page = { template: '<div />' }

async function start(opts: { served: () => Response | Promise<Response>; current?: string | null }) {
  const load = vi.fn()
  const fetchMock = vi.fn(async () => opts.served())
  vi.stubGlobal('fetch', fetchMock)
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'home', component: page },
      { path: '/settings', name: 'settings', component: page },
      { path: '/listings/new', name: 'listing-new', component: page },
      { path: '/gone', name: 'gone', component: () => Promise.reject(new Error('chunk')) },
    ],
  })
  stop = watchUpdates(router, { current: opts.current === undefined ? '/assets/index-old.js' : opts.current, load })
  await router.push('/')
  await flushPromises()
  const wait = (ms = 61_000) => vi.setSystemTime(Date.now() + ms)
  const show = async () => {
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
  }
  return { router, load, fetchMock, wait, show }
}

describe('updates', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    sessionStorage.clear()
  })
  afterEach(() => {
    stop()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('finds the entry script', () => {
    expect(entryScript(index('a-B_9'))).toBe('/assets/index-a-B_9.js')
    expect(entryScript('<script type="module" src="/src/main.ts"></script>')).toBeNull()
  })

  it('reloads when the app returns to a screen without input', async () => {
    const a = await start({ served: () => new Response(index('new')) })
    await a.show()
    expect(a.fetchMock).not.toHaveBeenCalled() // just loaded
    a.wait()
    await a.show()
    expect(a.load).toHaveBeenCalledExactlyOnceWith('/')
  })

  it('keeps a form and updates on leaving it', async () => {
    const a = await start({ served: () => new Response(index('new')) })
    await a.router.push('/listings/new')
    a.wait()
    await a.show()
    expect(a.load).not.toHaveBeenCalled()
    await a.router.push('/settings')
    expect(a.load).toHaveBeenCalledExactlyOnceWith('/settings')
  })

  it.each([
    ['the same release', () => new Response(index('old'))],
    ['an error page', () => new Response('oops', { status: 502 })],
    ['a page without scripts', () => new Response('<html></html>')],
    ['no network', () => Promise.reject(new Error('offline'))],
  ])('stays on %s', async (_name, served) => {
    const a = await start({ served })
    a.wait()
    await a.show()
    await a.router.push('/settings')
    expect(a.load).not.toHaveBeenCalled()
    expect(a.router.currentRoute.value.name).toBe('settings')
  })

  it('reloads for a screen whose file is gone, but not in a loop', async () => {
    const a = await start({ served: () => new Response(index('old')) })
    for (let i = 0; i < 2; i++) {
      window.dispatchEvent(new Event('vite:preloadError'))
      await a.router.push('/gone').catch(() => undefined)
    }
    expect(a.load).toHaveBeenCalledExactlyOnceWith('/gone')
  })

  it('does nothing on the dev server', async () => {
    const a = await start({ served: () => new Response(index('new')), current: null })
    a.wait()
    await a.show()
    expect(a.fetchMock).not.toHaveBeenCalled()
  })
})
