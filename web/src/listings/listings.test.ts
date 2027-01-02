import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from '../App.vue'
import type { Community } from '../api/types'
import CurrencySelect from '../components/CurrencySelect.vue'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, fakeListing, type Route } from '../test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

const maple: Community = {
  id: 7,
  slug: 'maple-house',
  title: 'Maple House',
  description: '',
  invite_policy: 'members',
  invite_quota: false,
  member_count: 4,
  created_at: '',
  membership: { role: 'member', status: 'active', joined_at: '' },
}
const friends: Community = { ...maple, id: 8, slug: 'old-friends', title: 'Old Friends' }

async function mountAt(path: string, routes: Record<string, Route> = {}) {
  const fake = fakeApi({
    currency: 'EUR',
    routes: { 'GET /api/v1/communities': () => [200, { communities: [maple, friends] }], ...routes },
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
  return { wrapper, router, fake }
}

async function waitForRoute(router: Router, name: string) {
  await vi.waitFor(() => expect(router.currentRoute.value.name).toBe(name))
  await flushPromises()
}

const feedCalls = (calls: { method: string; path: string }[]) => calls.filter((c) => c.method === 'GET' && c.path === '/api/v1/listings')

describe('feed', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('shows listing cards with exact prices and pages through the feed', async () => {
    let n = 0
    const { wrapper, fake } = await mountAt('/', {
      'GET /api/v1/listings': () => {
        n++
        return n === 1
          ? [200, { listings: [fakeListing(1, { title: 'Chairs' }), fakeListing(2, { title: 'Pram', price_type: 'free', price_amount: null, currency: null })], next_cursor: 'c1' }]
          : [200, { listings: [fakeListing(3, { title: 'Lamp', price_amount: '15.00', currency: 'EUR' })], next_cursor: null }]
      },
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('listing-card'))).toHaveLength(3))
    expect(wrapper.findAll(byTestId('listing-title')).map((t) => t.text())).toEqual(['Chairs', 'Pram', 'Lamp'])
    expect(wrapper.findAll(byTestId('listing-price')).map((t) => t.text().replace(/\s/g, ' '))).toEqual(['RUB 1,500.00', 'Free', '€15.00'])
    const urls = fake.fetch.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/api/v1/listings'))
    expect(urls).toEqual(['/api/v1/listings', '/api/v1/listings?cursor=c1'])
    expect(feedCalls(fake.calls)).toHaveLength(2)
  })

  it('keeps filters in the URL and sends them to the API', async () => {
    const { wrapper, router, fake } = await mountAt('/?q=chair&category=furniture')
    await vi.waitFor(() => expect(feedCalls(fake.calls).length).toBeGreaterThan(0))
    expect(String(fake.fetch.mock.calls.find((c) => String(c[0]).startsWith('/api/v1/listings?'))![0])).toBe('/api/v1/listings?q=chair&category=furniture')

    const chips = wrapper.find(byTestId('community-filter')).findAll('.v-chip')
    expect(chips.map((c) => c.text())).toEqual(['All', 'Maple House', 'Old Friends'])
    await chips[2]!.trigger('click')
    await vi.waitFor(() => expect(router.currentRoute.value.query.community).toBe('8'))
    await vi.waitFor(() => expect(String(fake.fetch.mock.calls.at(-1)![0])).toContain('community=8'))
    expect(router.currentRoute.value.query.q).toBe('chair')
  })

  it('takes a comma in the price range and keeps the text as typed', async () => {
    const { wrapper, router } = await mountAt('/?min=2')
    const input = wrapper.find(`${byTestId('filter-min')} input`)
    const el = input.element as HTMLInputElement
    expect(el.value).toBe('2')
    for (const [typed, min] of [['3', '3'], ['3,', '3'], ['3,1', '3.1'], ['3,14', '3.14'], ['1,500', '3.14']] as const) {
      await input.setValue(typed)
      await flushPromises()
      expect(router.currentRoute.value.query.min).toBe(min)
      expect(el.value).toBe(typed)
    }
    await router.replace('/?min=7') // e.g. a link
    await flushPromises()
    expect(el.value).toBe('7')
    await input.setValue('')
    await flushPromises()
    expect(router.currentRoute.value.query.min).toBeUndefined()
  })

  it('toggles a favourite from a card', async () => {
    const { wrapper, fake } = await mountAt('/', {
      'GET /api/v1/listings': () => [200, { listings: [fakeListing(5)], next_cursor: null }],
      'PUT /api/v1/listings/5/favorite': () => [204],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('favorite')).exists()).toBe(true))
    await wrapper.find(byTestId('favorite')).trigger('click')
    await flushPromises()
    expect(fake.calls.some((c) => c.method === 'PUT' && c.path === '/api/v1/listings/5/favorite')).toBe(true)
    expect(wrapper.find(byTestId('favorite')).attributes('aria-pressed')).toBe('true')
  })
})

describe('listing editor', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('posts a listing with a decimal string price and the chosen communities', async () => {
    let posted: unknown
    const { wrapper, router } = await mountAt('/listings/new', {
      'POST /api/v1/listings': ({ body }) => {
        posted = body
        return [201, fakeListing(42)]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('editor-title')).exists()).toBe(true))
    expect(wrapper.find(byTestId('editor-publish')).attributes('disabled')).toBeDefined()

    await wrapper.find(`${byTestId('editor-title')} input`).setValue('Oak chairs')
    await wrapper.find(`${byTestId('editor-description')} textarea`).setValue('Four of them')
    wrapper.findAllComponents({ name: 'VSelect' }).find((c) => c.attributes('data-testid') === 'editor-category')!.vm.$emit('update:modelValue', 'furniture')
    await wrapper.find(`${byTestId('editor-amount')} input`).setValue('1500,50') // a comma: some phones have no point on the keypad
    expect(wrapper.findComponent(CurrencySelect).props('modelValue')).toBe('EUR') // the preferred currency
    // Both communities are preselected and shown as checked; untick Old Friends.
    const inputs = () => wrapper.findAll(`${byTestId('editor-communities')} input[type="checkbox"]`)
    await vi.waitFor(() => expect(inputs().map((i) => (i.element as HTMLInputElement).checked)).toEqual([true, true]))
    await inputs()[1]!.trigger('click')
    await flushPromises()
    expect(inputs().map((i) => (i.element as HTMLInputElement).checked)).toEqual([true, false])
    await flushPromises()

    await wrapper.find(byTestId('editor-draft')).trigger('click')
    await waitForRoute(router, 'listing')
    expect(posted).toEqual({
      title: 'Oak chairs',
      description: 'Four of them',
      category: 'furniture',
      condition: 'good',
      price_type: 'fixed',
      price_amount: '1500.50',
      currency: 'EUR',
      visibility: 'communities',
      community_ids: [7],
      status: 'draft',
    })
  })

  it('omits price and communities for a free listing shown to everyone', async () => {
    let posted: Record<string, unknown> = {}
    const { wrapper, router } = await mountAt('/listings/new', {
      'POST /api/v1/listings': ({ body }) => {
        posted = body as Record<string, unknown>
        return [201, fakeListing(43)]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('editor-title')).exists()).toBe(true))
    await wrapper.find(`${byTestId('editor-title')} input`).setValue('Pram')
    wrapper.findAllComponents({ name: 'VSelect' }).find((c) => c.attributes('data-testid') === 'editor-category')!.vm.$emit('update:modelValue', 'kids')
    await wrapper.find(byTestId('editor-price-type')).findAll('button')[2]!.trigger('click')
    await wrapper.find(`${byTestId('editor-visibility')} input[value="instance"]`).setValue(true)
    await flushPromises()
    await wrapper.find('form').trigger('submit')
    await waitForRoute(router, 'listing')
    expect(posted).toMatchObject({ price_type: 'free', visibility: 'instance', status: 'active' })
    expect(posted).not.toHaveProperty('price_amount')
    expect(posted).not.toHaveProperty('community_ids')
  })
})

function choose(input: Element, files: File[]) {
  Object.defineProperty(input, 'files', { value: files, configurable: true })
  input.dispatchEvent(new Event('change'))
}

const jpegFile = (name: string) => new File([new Uint8Array([0xff, 0xd8, 0xff])], name, { type: 'image/jpeg' })

describe('photos', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('shows the cover on feed cards', async () => {
    const { wrapper } = await mountAt('/', {
      'GET /api/v1/listings': () => [200, { listings: [fakeListing(1, { cover_url: '/api/v1/photos/9/thumb?u=2&e=1&s=x' })], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-cover')).exists()).toBe(true))
  })

  it('uploads photos chosen for a new listing right after creating it', async () => {
    const uploads: unknown[] = []
    const { wrapper, router, fake } = await mountAt('/listings/new', {
      'POST /api/v1/listings': () => [201, fakeListing(42)],
      'POST /api/v1/listings/42/photos': () => {
        uploads.push(fake.fetch.mock.calls.at(-1)![1]!.body)
        return [201, { id: uploads.length, width: 10, height: 10, thumb_url: 't', full_url: 'f' }]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('photo-add')).exists()).toBe(true))
    choose(wrapper.find(byTestId('photo-input')).element, [jpegFile('a.jpg'), jpegFile('b.jpg'), new File(['x'], 'c.heic', { type: 'image/heic' })])
    await flushPromises()
    expect(wrapper.findAll(byTestId('photo-pending'))).toHaveLength(2) // the HEIC file is rejected client-side
    expect(document.body.textContent).toContain('c.heic: use JPEG, PNG or WebP')

    await wrapper.find(`${byTestId('editor-title')} input`).setValue('Table')
    wrapper.findAllComponents({ name: 'VSelect' }).find((c) => c.attributes('data-testid') === 'editor-category')!.vm.$emit('update:modelValue', 'furniture')
    await wrapper.find(`${byTestId('editor-amount')} input`).setValue('10')
    await wrapper.find('form').trigger('submit')
    await waitForRoute(router, 'listing')

    expect(uploads).toHaveLength(2)
    const first = uploads[0] as FormData
    expect(first).toBeInstanceOf(FormData)
    expect((first.get('photo') as File).name).toBe('a.jpg')
    const order = fake.calls.filter((c) => c.method === 'POST').map((c) => c.path)
    expect(order).toEqual(['/api/v1/listings', '/api/v1/listings/42/photos', '/api/v1/listings/42/photos'])
  })

  it('edits photos of an existing listing in place', async () => {
    const photo = (id: number) => ({ id, width: 10, height: 10, thumb_url: `t${id}`, full_url: `f${id}` })
    const { wrapper, fake } = await mountAt('/listings/5/edit', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { is_mine: true, photos: [photo(1), photo(2)] })],
      'DELETE /api/v1/listings/5/photos/1': () => [204],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('photo-tile'))).toHaveLength(2))
    await wrapper.findAll(byTestId('photo-remove'))[0]!.trigger('click')
    await flushPromises()
    expect(fake.calls.some((c) => c.method === 'DELETE' && c.path === '/api/v1/listings/5/photos/1')).toBe(true)
    expect(wrapper.findAll(byTestId('photo-tile'))).toHaveLength(1)
  })

  const past = (price_amount: string | null, replaced_at: string, currency = 'RUB') => ({ price_type: price_amount ? ('fixed' as const) : ('free' as const), price_amount, currency: price_amount && currency, replaced_at })

  it('draws the price history and reads it out', async () => {
    const { wrapper } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { price_history: [past('2000.00', '2026-12-10T12:00:00Z'), past(null, '2026-12-12T12:00:00Z')] })],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('price-chart')).exists()).toBe(true))
    expect(wrapper.find(byTestId('price-change')).text()).toBe('-25% since the first price')
    expect(wrapper.find(byTestId('price-dates')).text()).toMatch(/Dec 1, 2026\s*today/)
    expect(wrapper.findAll(byTestId('past-price')).map((p) => p.text().replace(/\s/g, ' '))).toEqual(['Free until Dec 12, 2026', 'RUB 2,000.00 until Dec 10, 2026'])

    const chart = wrapper.find(byTestId('price-chart'))
    const readout = () => wrapper.find(byTestId('price-readout')).text().replace(/\s/g, ' ')
    await chart.trigger('focus')
    expect(readout()).toBe('RUB 1,500.00 since Dec 12, 2026')
    await chart.trigger('keydown', { key: 'ArrowLeft' })
    await chart.trigger('keydown', { key: 'ArrowLeft' })
    await chart.trigger('keydown', { key: 'ArrowLeft' })
    expect(readout()).toBe('RUB 2,000.00 Dec 1, 2026 – Dec 10, 2026')
    await chart.trigger('blur')
    expect(wrapper.find(byTestId('price-readout')).exists()).toBe(false)
  })

  it('lists prices in several currencies instead of drawing them', async () => {
    const { wrapper } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { price_history: [past('20.00', '2026-12-10T12:00:00Z', 'EUR')] })],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('past-price')).exists()).toBe(true))
    expect(wrapper.find(byTestId('price-chart')).exists()).toBe(false)
    expect(wrapper.find(`${byTestId('price-history')} details`).attributes('open')).toBeDefined()
  })

  it('shows no history for a price that never changed', async () => {
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5)] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-price')).exists()).toBe(true))
    expect(wrapper.find(byTestId('price-history')).exists()).toBe(false)
  })

  it('deletes an own listing after a confirmation, and explains a refusal', async () => {
    let status = 409
    const { wrapper, router } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { is_mine: true })],
      'DELETE /api/v1/listings/5': () => (status === 204 ? [204] : [status, { error: { code: 'conflict', message: 'x' } }]),
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('delete-listing')).exists()).toBe(true))
    await wrapper.find(byTestId('delete-listing')).trigger('click')
    await flushPromises()
    const confirm = () => (document.querySelector(byTestId('delete-confirm')) as HTMLElement).click()
    confirm()
    await vi.waitFor(() => expect(document.body.textContent).toContain('cannot be deleted now'))
    status = 204
    confirm()
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('my-listings'))
  })

  it.each([
    ['of somebody else', { is_mine: false }],
    ['that is reserved', { is_mine: true, status: 'reserved' }],
  ] as const)('offers no deletion of a listing %s', async (_, extra) => {
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5, extra)] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-title')).exists()).toBe(true))
    expect(wrapper.find(byTestId('delete-listing')).exists()).toBe(false)
  })

  it('downloads my data from the settings', async () => {
    const createObjectURL = vi.fn((_: Blob) => 'blob:x')
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL, revokeObjectURL: vi.fn() }))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    const { wrapper } = await mountAt('/settings', { 'GET /api/v1/me/export': () => [200, 'zip'] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('export-data')).exists()).toBe(true))
    await wrapper.find(byTestId('export-data')).trigger('click')
    await vi.waitFor(() => expect(click).toHaveBeenCalled())
    expect(createObjectURL.mock.calls[0]![0].size).toBeGreaterThan(0)
    click.mockRestore()
  })
})
