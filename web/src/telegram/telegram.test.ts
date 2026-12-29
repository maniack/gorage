import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from '../App.vue'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, type FakeApiOptions } from '../test/fakeApi'
import { botLink, startAppPath } from './startapp'

const byTestId = (id: string) => `[data-testid="${id}"]`
let wrapper: VueWrapper | undefined

async function mountAt(path: string, api: FakeApiOptions, token?: string) {
  const calls = fakeApi(api)
  if (token) localStorage.setItem('gorage.session', token)
  window.innerWidth = 1280
  vuetify.display.update()
  i18n.global.locale.value = 'en'
  const pinia = createPinia()
  setActivePinia(pinia)
  const router = createAppRouter(createMemoryHistory())
  wrapper = mount(App, { global: { plugins: [pinia, i18n, vuetify, router] }, attachTo: document.body })
  await router.push(path)
  await router.isReady()
  await flushPromises()
  return { wrapper, router, api: calls }
}

async function waitForRoute(router: Router, name: string) {
  await vi.waitFor(() => expect(router.currentRoute.value.name).toBe(name))
  await flushPromises()
}

describe('startAppPath', () => {
  it.each([
    ['inv_AbC-12_x', '/join/AbC-12_x'],
    ['l_42', '/listings/42'],
    ['l_0', null],
    ['d_9_012345', '/deals/9?code=012345'],
    ['d_9_12345', null],
    ['d_9_1234567', null],
    ['l_42x', null],
    ['inv_', null],
    ['inv_a/b', null],
    ['other', null],
    ['', null],
    [undefined, null],
  ])('%s → %s', (param, want) => {
    expect(startAppPath(param)).toBe(want)
  })

  it('builds bot links', () => {
    expect(botLink('gorage_bot')).toBe('https://t.me/gorage_bot')
    expect(botLink('gorage_bot', 'inv_x')).toBe('https://t.me/gorage_bot?start=inv_x')
  })
})

describe('Telegram in the browser', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('renders the Login Widget in redirect mode, without eval', async () => {
    const { wrapper, router } = await mountAt('/listings/5', { bot: 'gorage_test_bot', dev: false })
    await waitForRoute(router, 'signin')
    const script = wrapper.find(byTestId('telegram-login')).element.querySelector('script')!
    expect(script.src).toBe('https://telegram.org/js/telegram-widget.js?22')
    expect(script.dataset.telegramLogin).toBe('gorage_test_bot')
    expect(script.dataset.authUrl).toBe(window.location.origin + '/signin?redirect=/listings/5')
    expect(script.dataset.onauth).toBeUndefined() // the widget evals it; the CSP forbids eval
    expect(script.dataset.requestAccess).toBeUndefined() // notifications need /start, not write access
  })

  it.each([
    ['/join/AbC-1_x', '?startapp=inv_AbC-1_x'],
    ['/listings/5', '?startapp=l_5'],
    ['/settings', '?startapp'],
    ['//evil.example/join/x', '?startapp'],
  ])('offers the Mini App on the sign-in page, keeping %s', async (path, want) => {
    const { wrapper } = await mountAt('/signin?redirect=' + encodeURIComponent(path), { bot: 'gorage_test_bot', dev: false })
    await vi.waitFor(() => expect(wrapper.find(byTestId('open-in-telegram')).exists()).toBe(true))
    expect(wrapper.find(byTestId('open-in-telegram')).attributes('href')).toBe('https://t.me/gorage_test_bot' + want)
  })

  it('reports the sign-in steps to Faro without personal data', async () => {
    const pushEvent = vi.fn()
    vi.stubGlobal('faro', { api: { pushEvent } })
    const { router } = await mountAt('/signin?redirect=/join/SECRETCODE&id=100003&first_name=Clara&auth_date=1766200000&hash=abc', { bot: 'gorage_test_bot', dev: false, currency: 'EUR' })
    await waitForRoute(router, 'join')
    // Events that earlier tests left waiting come first.
    expect(pushEvent.mock.calls.slice(-2)).toEqual([
      ['signin_shown', { where: 'browser', to: 'invite', widget_returned: 'true' }],
      ['signin_ok', { method: 'widget' }],
    ])
  })

  it('reports why a sign-in failed and that the widget did not load', async () => {
    const pushEvent = vi.fn()
    vi.stubGlobal('faro', { api: { pushEvent } })
    const { wrapper } = await mountAt('/signin?id=1&hash=bad', {
      bot: 'gorage_test_bot',
      dev: false,
      routes: { 'POST /api/v1/auth/telegram/widget': () => [401, { error: { code: 'unauthorized', message: 'bad signature' } }] },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('telegram-login') + ' script').exists()).toBe(true))
    wrapper.find(byTestId('telegram-login') + ' script').element.dispatchEvent(new Event('error'))
    expect(pushEvent).toHaveBeenCalledWith('signin_failed', { method: 'widget', code: 'unauthorized' })
    expect(pushEvent).toHaveBeenCalledWith('signin_widget_failed', { reason: 'script' })
  })

  it('signs in with the fields the widget redirects back with', async () => {
    const { router, api } = await mountAt('/signin?redirect=/listings/5&id=100003&first_name=Clara&auth_date=1766200000&hash=abc', {
      bot: 'gorage_test_bot',
      dev: false,
      currency: 'EUR',
    })
    await waitForRoute(router, 'listing')
    expect(router.currentRoute.value.fullPath).toBe('/listings/5')
    expect(api.calls.find((c) => c.path === '/api/v1/auth/telegram/widget')?.body).toEqual({
      id: '100003',
      first_name: 'Clara',
      auth_date: '1766200000',
      hash: 'abc',
    })
    expect(localStorage.getItem('gorage.session')).toBe('tok-tg')
  })

  it('reports a rejected widget sign-in and clears the fields', async () => {
    const { wrapper, router } = await mountAt('/signin?id=1&hash=bad', {
      bot: 'gorage_test_bot',
      dev: false,
      routes: { 'POST /api/v1/auth/telegram/widget': () => [401, { error: { code: 'unauthorized', message: 'bad signature' } }] },
    })
    await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/signin'))
    await flushPromises()
    expect(wrapper.text()).toContain('Something went wrong')
  })

  it('offers dev sign-in next to the widget in dev mode', async () => {
    const { wrapper } = await mountAt('/', { bot: 'gorage_test_bot' })
    expect(wrapper.find(byTestId('telegram-login')).exists()).toBe(true)
    expect(wrapper.findAll(byTestId('dev-user'))).toHaveLength(2)
  })

  it('asks to start the bot until bot_started, and remembers a dismissal', async () => {
    const { wrapper } = await mountAt('/', { bot: 'gorage_test_bot', currency: 'EUR' }, 'tok-old')
    const link = wrapper.find(byTestId('bot-banner-link'))
    expect(link.attributes('href')).toBe('https://t.me/gorage_test_bot')
    await wrapper.find(byTestId('bot-banner')).find('.v-alert__close button').trigger('click')
    expect(wrapper.find(byTestId('bot-banner')).exists()).toBe(false)
    expect(localStorage.getItem('gorage.botBannerDismissed')).toBe('1')
  })

  it('shows no banner once the bot is started or without a bot', async () => {
    let m = await mountAt('/', { bot: 'gorage_test_bot', botStarted: true, currency: 'EUR' }, 'tok-old')
    expect(m.wrapper.find(byTestId('bot-banner')).exists()).toBe(false)
    m.wrapper.unmount()
    m = await mountAt('/', { currency: 'EUR' }, 'tok-old')
    expect(m.wrapper.find(byTestId('bot-banner')).exists()).toBe(false)
  })

  it('keeps the bot link in Settings', async () => {
    const { wrapper, router } = await mountAt('/settings', { bot: 'gorage_test_bot', currency: 'EUR' }, 'tok-old')
    await waitForRoute(router, 'settings')
    await vi.waitFor(() => expect(wrapper.find(byTestId('settings-start-bot')).exists()).toBe(true))
    expect(wrapper.find(byTestId('settings-start-bot')).attributes('href')).toBe('https://t.me/gorage_test_bot')
  })
})
