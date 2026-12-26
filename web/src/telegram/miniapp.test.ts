import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '../router'
import { useAuthStore } from '../stores/auth'
import { fakeApi } from '../test/fakeApi'

// A stand-in for the Telegram client: the SDK talks to it through these.
const tg = vi.hoisted(() => {
  const subs: ((v: boolean) => void)[] = []
  let dark = false
  const isDark = Object.assign(() => dark, {
    sub: (fn: (v: boolean) => void) => {
      subs.push(fn)
      return () => undefined
    },
  })
  const avail = () => Object.assign(vi.fn(), { ifAvailable: vi.fn(() => ({ ok: true, data: Promise.resolve() })), isAvailable: () => true })
  return {
    startParam: 'l_7' as string | undefined,
    userId: 100003,
    clicks: [] as (() => void)[],
    setDark(v: boolean) {
      dark = v
      subs.forEach((fn) => fn(v))
    },
    isDark,
    avail,
  }
})

vi.mock('@tma.js/sdk-vue', () => ({
  isTMA: () => true,
  init: vi.fn(),
  retrieveLaunchParams: () => ({ tgWebAppStartParam: tg.startParam, tgWebAppData: { user: { id: tg.userId } } }),
  retrieveRawInitData: () => 'query_id=1&user=%7B%22id%22%3A100003%7D&hash=abc',
  themeParams: { mount: tg.avail(), isDark: tg.isDark },
  miniApp: { mount: tg.avail(), ready: tg.avail() },
  viewport: { mount: tg.avail(), expand: tg.avail() },
  backButton: {
    mount: tg.avail(),
    isMounted: () => true,
    show: vi.fn(),
    hide: vi.fn(),
    onClick: (fn: () => void) => tg.clicks.push(fn),
  },
  openTelegramLink: Object.assign(vi.fn(), { isAvailable: () => true }),
}))

const sdk = await import('@tma.js/sdk-vue')
const { startMiniApp, bindBackButton, openTelegram, watchTelegramTheme } = await import('./miniapp')

describe('Mini App', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
    window.history.replaceState(null, '', '/')
    setActivePinia(createPinia())
  })

  it('routes a startapp link and reports the launch', () => {
    const launch = startMiniApp()
    expect(launch).toEqual({ initData: expect.stringContaining('hash=abc'), userId: 100003, startPath: '/listings/7' })
    expect(window.location.pathname).toBe('/listings/7')
  })

  it('follows the link once, not again after a reload', () => {
    startMiniApp()
    window.history.replaceState(null, '', '/')
    startMiniApp()
    expect(window.location.pathname).toBe('/')
  })

  it('leaves a deep link alone', () => {
    window.history.replaceState(null, '', '/deals/3')
    startMiniApp()
    expect(window.location.pathname).toBe('/deals/3')
  })

  it('signs in with initData when there is no session', async () => {
    startMiniApp()
    const api = fakeApi({ bot: 'gorage_test_bot' })
    await useAuthStore().ensureLoaded()
    const call = api.calls.find((c) => c.path === '/api/v1/auth/telegram/webapp')
    expect(call?.body).toEqual({ init_data: expect.stringContaining('hash=abc') })
    expect(useAuthStore().me?.tg_id).toBe(100003)
  })

  it('replaces a stored session of another account, keeps one of the same', async () => {
    startMiniApp()
    localStorage.setItem('gorage.session', 'tok-boris') // fakeApi: the stored token is Boris (100002)
    let api = fakeApi({ bot: 'gorage_test_bot' })
    await useAuthStore().ensureLoaded()
    expect(api.calls.some((c) => c.path === '/api/v1/auth/telegram/webapp')).toBe(true)

    setActivePinia(createPinia())
    tg.userId = 100002
    startMiniApp()
    api = fakeApi({ bot: 'gorage_test_bot' })
    await useAuthStore().ensureLoaded()
    expect(api.calls.some((c) => c.path === '/api/v1/auth/telegram/webapp')).toBe(false)
    tg.userId = 100003
  })

  it('shows the back button off the feed and goes home after a deep link', async () => {
    startMiniApp()
    tg.clicks.length = 0
    const router = createAppRouter(createMemoryHistory())
    bindBackButton(router)
    fakeApi({ currency: 'EUR' })
    localStorage.setItem('gorage.session', 'tok-boris')
    await router.push('/settings')
    expect(sdk.backButton.show).toHaveBeenCalled()
    tg.clicks[0]!()
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('home'))
    expect(sdk.backButton.hide).toHaveBeenCalled()
  })

  it('follows the Telegram theme and opens t.me links inside Telegram', () => {
    startMiniApp()
    const seen: boolean[] = []
    expect(watchTelegramTheme((d) => seen.push(d))).toBe(false)
    tg.setDark(true)
    expect(seen).toEqual([true])
    expect(openTelegram('https://t.me/gorage_test_bot')).toBe(true)
    expect(sdk.openTelegramLink).toHaveBeenCalledWith('https://t.me/gorage_test_bot')
  })
})
