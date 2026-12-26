import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { useAuthStore } from '../stores/auth'
import { fakeApi, fakeListing, type FakeApiOptions } from '../test/fakeApi'
import { formatApprox } from './price'

let wrapper: VueWrapper | undefined
const approx = () => wrapper!.findAll('[data-testid="approx-price"]').map((e) => e.text().replace(/\s/g, ' '))

async function mountAt(path: string, opts: FakeApiOptions) {
  const listings = [
    fakeListing(1, { price_amount: '180', currency: 'EUR' }),
    fakeListing(2, { price_amount: '4000', currency: 'RUB' }),
    fakeListing(3, { price_amount: '10', currency: 'GEL' }),
    fakeListing(4, { price_type: 'free', price_amount: null, currency: null }),
  ]
  const fake = fakeApi({
    currency: 'RUB',
    ...opts,
    routes: {
      'GET /api/v1/listings': () => [200, { listings, next_cursor: null }],
      'GET /api/v1/listings/1': () => [200, listings[0]],
    },
  })
  localStorage.setItem('gorage.session', 'stored')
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
  await vi.waitFor(() => expect(wrapper!.find('[data-testid="listing-price"]').exists()).toBe(true))
  return fake
}

describe('approximate prices', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('rounds to whole units from 100 up', () => {
    expect(formatApprox(15822.7, 'RUB', 'en')).toBe('≈ RUB 15,823'.replace(' 15', '\u00a015'))
    expect(formatApprox(9.994, 'EUR', 'en')).toBe('≈ €9.99')
  })

  it('shows foreign prices in the preferred currency, with the attribution', async () => {
    await mountAt('/', { rates: { RUB: '1', EUR: '0.01' } })
    expect(approx()).toEqual(['≈ RUB 18,000']) // not for RUB, GEL (no rate) or free
    expect(wrapper!.get('[data-testid="fx-attribution"] a').attributes('href')).toBe('https://www.exchangerate-api.com')
  })

  it('shows it on the listing page', async () => {
    await mountAt('/listings/1', { rates: { RUB: '1', EUR: '0.01' } })
    expect(approx()).toEqual(['≈ RUB 18,000'])
  })

  it('shows nothing without rates or with stale ones', async () => {
    await mountAt('/', {})
    expect(approx()).toEqual([])
    expect(wrapper!.find('[data-testid="fx-attribution"]').exists()).toBe(false)
    wrapper!.unmount()
    await mountAt('/', { rates: { RUB: '1', EUR: '0.01' }, ratesAsOf: new Date(Date.now() - 4 * 86_400_000).toISOString() })
    expect(approx()).toEqual([])
  })

  it('reloads the rates when the currency changes', async () => {
    const { calls } = await mountAt('/', { rates: { RUB: '1', EUR: '0.01', USD: '0.0125' } })
    await useAuthStore().updateMe({ preferred_currency: 'USD' })
    await flushPromises()
    expect(calls.filter((c) => c.path === '/api/v1/fx/rates')).toHaveLength(2)
    expect(approx().length).toBeGreaterThan(1)
  })
})
