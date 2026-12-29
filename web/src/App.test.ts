import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from './App.vue'
import CurrencySelect from './components/CurrencySelect.vue'
import { i18n, type Locale } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import { fakeApi, type FakeApiOptions } from './test/fakeApi'

let wrapper: VueWrapper | undefined

async function mountAt(path: string, opts: { locale?: Locale; token?: string; api?: FakeApiOptions; width?: number } = {}) {
  const api = fakeApi(opts.api)
  if (opts.token) localStorage.setItem('gorage.session', opts.token)
  window.innerWidth = opts.width ?? 1280
  // The shared Vuetify instance loses its resize listener when a previous
  // test's app unmounts; update() re-reads the width.
  vuetify.display.update()
  i18n.global.locale.value = opts.locale ?? 'en'
  const pinia = createPinia()
  setActivePinia(pinia)
  const router = createAppRouter(createMemoryHistory())
  wrapper = mount(App, { global: { plugins: [pinia, i18n, vuetify, router] }, attachTo: document.body })
  await router.push(path)
  await router.isReady()
  await flushPromises()
  return { wrapper, router, api }
}

const byTestId = (id: string) => `[data-testid="${id}"]`

// Route components are lazy imports, which take more than a microtask.
async function waitForRoute(router: Router, name: string, fullPath?: string) {
  await vi.waitFor(() => {
    expect(router.currentRoute.value.name).toBe(name)
    if (fullPath) expect(router.currentRoute.value.fullPath).toBe(fullPath)
  })
  await flushPromises()
}

describe('app shell', () => {
  beforeEach(() => {
    localStorage.clear()
  })
  afterEach(() => {
    wrapper?.unmount()
    wrapper = undefined
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('sends an anonymous visitor to sign-in with the dev user list and no app chrome', async () => {
    const { wrapper, router } = await mountAt('/')
    expect(router.currentRoute.value.name).toBe('signin')
    expect(wrapper.findAll(byTestId('dev-user')).map((n) => n.find('.v-list-item-title').text())).toEqual(['Anna Admin', 'Boris'])
    expect(wrapper.find(byTestId('user-menu')).exists()).toBe(false)
    expect(wrapper.find(byTestId('search')).exists()).toBe(false)
  })

  it('says sign-in is not configured when neither Telegram nor dev sign-in is on', async () => {
    const { wrapper } = await mountAt('/', { api: { dev: false } })
    expect(wrapper.find(byTestId('signin-unavailable')).text()).toBe('Sign-in is not configured on this server.')
    expect(wrapper.find(byTestId('dev-user')).exists()).toBe(false)
  })

  it('asks a new user for a currency, then shows the feed in their language', async () => {
    const { wrapper, router, api } = await mountAt('/')
    await wrapper.findAll(byTestId('dev-user'))[0]!.trigger('click')
    await waitForRoute(router, 'welcome')

    expect(wrapper.find(byTestId('welcome-title')).text()).toBe('Добро пожаловать, Anna Admin!') // account language is ru
    expect(localStorage.getItem('gorage.session')).toBe('tok-100001')
    expect(wrapper.find(byTestId('welcome-continue')).attributes('disabled')).toBeDefined()

    await wrapper.findComponent(CurrencySelect).setValue('EUR')
    await wrapper.find('form').trigger('submit')
    await waitForRoute(router, 'home')

    expect(api.calls.find((c) => c.method === 'PATCH')).toMatchObject({ body: { preferred_currency: 'EUR' }, auth: 'Bearer tok-100001' })
    expect(wrapper.find(byTestId('top-nav')).text()).toContain('Лента')
  })

  it('returns to a deep link after sign-in', async () => {
    const { wrapper, router } = await mountAt('/listings/123', { api: { currency: 'RUB' } })
    expect(router.currentRoute.value.fullPath).toBe('/signin?redirect=/listings/123')
    await wrapper.findAll(byTestId('dev-user'))[1]!.trigger('click')
    await waitForRoute(router, 'listing', '/listings/123')
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-title')).text()).toBe('Listing 123'))
  })

  it('restores a stored session on a deep link', async () => {
    const { wrapper, router } = await mountAt('/listings/7', { token: 'stored', api: { currency: 'USD' } })
    expect(router.currentRoute.value.name).toBe('listing')
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-title')).text()).toBe('Listing 7'))
  })

  it('drops a rejected stored session', async () => {
    const { router } = await mountAt('/settings', { token: 'stale', api: { meStatus: 401 } })
    expect(router.currentRoute.value.name).toBe('signin')
    expect(localStorage.getItem('gorage.session')).toBeNull()
  })

  it('tells a banned user why they are signed out', async () => {
    const { wrapper, router } = await mountAt('/', { token: 'stored', api: { meStatus: 403 } })
    expect(router.currentRoute.value.name).toBe('signin')
    expect(wrapper.text()).toContain('This account is banned')
  })

  it.each([
    ['0123456789abcdef0123456789abcdef01234567', '0123456'],
    ['v1.2.0', 'v1.2.0'],
  ])('shows the copyright and the version %s on wide screens only', async (version, shown) => {
    const routes = { 'GET /api/v1/config': () => [200, { dev: true, version }] as [number, unknown] }
    const { wrapper } = await mountAt('/', { token: 'stored', api: { currency: 'EUR', routes } })
    await vi.waitFor(() => expect(wrapper.find(byTestId('version')).text()).toBe(shown))
    expect(wrapper.find(byTestId('about')).text()).toContain('Garage Sale © 2026')
    wrapper.unmount()
    const phone = await mountAt('/', { token: 'stored', width: 390, api: { currency: 'EUR', routes } })
    expect(phone.wrapper.find(byTestId('about')).exists()).toBe(false)
  })

  it('keeps the filters of the feed when searching', async () => {
    const { wrapper, router } = await mountAt('/?category=kids', { token: 'stored', api: { currency: 'EUR' } })
    const input = wrapper.find(`${byTestId('search')} input`)
    await input.setValue('pram')
    await input.trigger('keydown', { key: 'Enter' })
    await vi.waitFor(() => expect(router.currentRoute.value.query).toEqual({ category: 'kids', q: 'pram' }))
  })

  it('shows not found for unknown paths', async () => {
    const { wrapper } = await mountAt('/no/such/page', { token: 'stored', api: { currency: 'USD' } })
    expect(wrapper.text()).toContain('Page not found')
  })

  it('has a desktop app bar with sections, search and the account menu', async () => {
    const { wrapper, router } = await mountAt('/', { token: 'stored', api: { currency: 'USD' } })
    expect(wrapper.find(byTestId('top-nav')).text()).toContain('Feed')
    expect(wrapper.find(byTestId('bottom-nav')).exists()).toBe(false)

    const search = wrapper.find(`${byTestId('search')} input`)
    await search.setValue('  chair ')
    await search.trigger('keydown', { key: 'Enter' })
    await waitForRoute(router, 'home', '/?q=chair')
    expect(wrapper.find(byTestId('search-title')).text()).toContain('“chair”')
    await vi.waitFor(() => expect(wrapper.find(byTestId('feed-empty')).text()).toContain('Nothing found'))

    await wrapper.find(byTestId('user-menu')).trigger('click')
    await flushPromises()
    const menu = document.body.querySelector(byTestId('menu-settings'))
    expect(menu).not.toBeNull()
    expect(document.body.textContent).toContain('Boris')
    ;(menu as HTMLElement).click()
    await waitForRoute(router, 'settings')
  })

  it('signs out from the account menu', async () => {
    const { wrapper, router, api } = await mountAt('/', { token: 'stored', api: { currency: 'USD' } })
    await wrapper.find(byTestId('user-menu')).trigger('click')
    await flushPromises()
    ;(document.body.querySelector(byTestId('menu-signout')) as HTMLElement).click()
    await waitForRoute(router, 'signin')
    expect(api.calls.some((c) => c.method === 'DELETE' && c.path === '/api/v1/auth/session')).toBe(true)
    expect(localStorage.getItem('gorage.session')).toBeNull()
  })

  it('collapses search behind an icon on phones', async () => {
    const { wrapper } = await mountAt('/', { token: 'stored', api: { currency: 'USD' }, width: 390 })
    expect(wrapper.find(byTestId('top-nav')).exists()).toBe(false)
    expect(wrapper.find(byTestId('search')).exists()).toBe(false)
    await wrapper.find(byTestId('search-toggle')).trigger('click')
    expect(wrapper.find(byTestId('search')).exists()).toBe(true)
    expect(wrapper.find(byTestId('user-menu')).exists()).toBe(true)
  })

  it('turns a live notification into a toast with a link, as plain text', async () => {
    const { wrapper, router } = await mountAt('/', { token: 'stored', api: { currency: 'USD' } })
    const { useLiveStore } = await import('./stores/live')
    useLiveStore().dispatch({
      event: 'notification',
      data: JSON.stringify({ text: '<b>Fyodor</b> wants to join <b>Old Friends</b>.<img src=x onerror=alert(1)>', button_text: 'Review', path: '/communities/7?tab=members' }),
    })
    await flushPromises()
    const toast = document.body.querySelector(byTestId('toast'))!
    expect(toast.textContent).toContain('Fyodor wants to join Old Friends.')
    expect(toast.querySelector('b, img')).toBeNull()
    ;(document.body.querySelector(byTestId('toast-action')) as HTMLElement).click()
    await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/communities/7?tab=members'))
    void wrapper
  })

  it('saves account settings and keeps the theme on the device', async () => {
    const { wrapper, api } = await mountAt('/settings', { token: 'stored', api: { currency: 'USD' } })
    expect(wrapper.find(byTestId('account-name')).text()).toBe('Boris')
    expect(wrapper.findComponent(CurrencySelect).props('modelValue')).toBe('USD')

    await wrapper.find(byTestId('language-ru')).trigger('click')
    await flushPromises()
    expect(api.calls.at(-1)).toMatchObject({ method: 'PATCH', body: { language: 'ru' } })
    expect(wrapper.find('h1').text()).toBe('Настройки')
    expect(document.documentElement.lang).toBe('ru')

    await wrapper.findComponent(CurrencySelect).setValue('GEL')
    await flushPromises()
    expect(api.calls.filter((c) => c.method === 'PATCH').at(-1)).toMatchObject({ body: { preferred_currency: 'GEL' } })
    expect(api.calls.at(-1)).toMatchObject({ method: 'GET', path: '/api/v1/fx/rates' }) // estimates follow

    await wrapper.find(byTestId('theme-dark')).trigger('click')
    await flushPromises()
    expect(vuetify.theme.global.name.value).toBe('dark')
    expect(localStorage.getItem('gorage.theme')).toBe('dark')
  })
})
