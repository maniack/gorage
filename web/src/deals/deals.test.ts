import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from '../App.vue'
import type { Conversation, Deal } from '../api/types'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, fakeListing, type Route } from '../test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, routes: Record<string, Route>) {
  const fake = fakeApi({ currency: 'EUR', routes })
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

const deal = (extra: Partial<Deal> = {}): Deal => ({
  id: 9,
  status: 'reserved',
  created_at: '2026-12-20T10:00:00Z',
  closed_at: null,
  agreed_price: '3800.00',
  currency: 'RUB',
  role: 'seller',
  seller_confirmed_at: null,
  buyer_confirmed_at: null,
  auto_completed: false,
  autoconfirm_at: null,
  cancelled_by_me: false,
  listing: { id: 5, title: 'Oak chairs', status: 'reserved', cover_url: null },
  counterpart: { id: 3, display_name: 'Clara', avatar_url: null },
  contact: { name: '@clara', username: 'clara', link: 'https://t.me/clara' },
  conversation_id: 3,
  reviews: [],
  ...extra,
})

describe('deals', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('lets the seller reserve from the chat at the buyer’s last offer', async () => {
    let posted: unknown
    const conv: Conversation = {
      id: 3,
      listing: { id: 5, title: 'Oak chairs', status: 'active', price_type: 'negotiable', price_amount: '4000.00', currency: 'RUB', cover_url: null },
      counterpart: { id: 3, display_name: 'Clara', avatar_url: null },
      role: 'seller',
      last_message: { body: '', offer_amount: '3500', mine: false },
      unread: 0,
      last_message_at: '2026-12-20T10:00:00Z',
      buyer_id: 3,
    }
    const { wrapper, router } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [{ id: 1, author_id: 3, mine: false, body: '', offer_amount: '3500', created_at: '2026-12-20T10:00:00Z', read_at: null }], next_cursor: null }],
      'POST /api/v1/listings/5/deals': ({ body }) => {
        posted = body
        return [201, deal()]
      },
      'GET /api/v1/deals/9': () => [200, deal()],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('reserve')).exists()).toBe(true))
    await wrapper.find(byTestId('reserve')).trigger('click')
    await flushPromises()
    expect((document.querySelector(`${byTestId('reserve-price')} input`) as HTMLInputElement).value).toBe('3500')
    ;(document.querySelector(byTestId('reserve-confirm')) as HTMLElement).click()
    await waitForRoute(router, 'deal')
    expect(posted).toEqual({ buyer_id: 3, agreed_price: '3500' })
  })

  it('reserves at the agreed price, even if the seller named it', async () => {
    const conv: Conversation = {
      id: 3,
      listing: { id: 5, title: 'Oak chairs', status: 'active', price_type: 'negotiable', price_amount: '4000.00', currency: 'RUB', cover_url: null },
      counterpart: { id: 3, display_name: 'Clara', avatar_url: null },
      role: 'seller',
      last_message: { body: '', offer_amount: '3800', mine: true },
      unread: 0,
      last_message_at: '2026-12-20T10:00:00Z',
      buyer_id: 3,
    }
    let accepted = false // by the buyer, after the page was opened
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, accepted ? { ...conv, agreed_amount: '3800' } : conv],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [{ id: 1, author_id: 3, mine: false, body: '', offer_amount: '3500', created_at: '2026-12-20T10:00:00Z', read_at: null }], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('reserve')).exists()).toBe(true))
    accepted = true
    await wrapper.find(byTestId('reserve')).trigger('click')
    await flushPromises()
    expect((document.querySelector(`${byTestId('reserve-price')} input`) as HTMLInputElement).value).toBe('3800')
    expect(document.querySelector(byTestId('reserve-price'))!.textContent).toContain('You both agreed on this price')
    const input = document.querySelector(`${byTestId('reserve-price')} input`) as HTMLInputElement
    input.value = '3800,50' // a comma must not hide the warning
    input.dispatchEvent(new Event('input'))
    await vi.waitFor(() => expect(document.querySelector(byTestId('reserve-price'))!.textContent).toContain('it counts as your cancellation'))
    input.value = '3700'
    input.dispatchEvent(new Event('input'))
    await vi.waitFor(() => expect(document.querySelector(byTestId('reserve-price'))!.textContent).toContain('the buyer will be warned'))
  })

  it('shows the mark of an experienced partner', async () => {
    const { wrapper } = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ counterpart_experienced: true })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('experienced')).text()).toBe('Experienced member'))
  })

  it('shows the buyer a code only when asked', async () => {
    const { wrapper } = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ role: 'buyer', code_works: true, handover_code: '012345' })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('handover-show')).exists()).toBe(true))
    expect(wrapper.text()).not.toContain('012 345')
    await wrapper.find(byTestId('handover-show')).trigger('click')
    expect(wrapper.find(byTestId('handover-code')).text()).toBe('012 345')
    expect(wrapper.find(`${byTestId('handover-buyer')} svg path`).attributes('d')).toMatch(/^M3,3h1v1h-1z/) // the corner of a finder pattern
    expect(wrapper.text()).toContain('Never send it in a chat')
  })

  it('fills in a scanned code, but the seller confirms', async () => {
    const sent: unknown[] = []
    const { wrapper, router } = await mountAt('/deals/9?code=012345', {
      'GET /api/v1/deals/9': () => [200, deal({ code_works: true })],
      'POST /api/v1/deals/9/handover': ({ body }) => {
        sent.push(body)
        return sent.length === 1 ? [422, { error: { code: 'wrong_code', message: 'x' } }] : [200, deal({ status: 'completed', met: true })]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('handover-seller')).exists()).toBe(true))
    expect((wrapper.find(`${byTestId('handover-input')} input`).element as HTMLInputElement).value).toBe('012345')
    await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/deals/9')) // not left in the address bar
    expect(sent).toEqual([])
    await wrapper.find(byTestId('handover-seller')).trigger('submit')
    await vi.waitFor(() => expect(wrapper.text()).toContain('The code does not match'))
    await wrapper.find(`${byTestId('handover-input')} input`).setValue('543 210')
    await wrapper.find(byTestId('handover-seller')).trigger('submit')
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-met')).exists()).toBe(true))
    expect(sent).toEqual([{ code: '012345' }, { code: '543210' }])
  })

  it('says whose cancellation it will be when the price was raised', async () => {
    const raised = { consent_price: '3500.00', free_cancel_until: '2026-12-23T10:00:00Z' }
    const buyer = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ role: 'buyer', ...raised })] })
    await vi.waitFor(() => expect(buyer.wrapper.find(byTestId('deal-price-changed')).text()).toContain('Until Dec 23, 2026 a cancellation will not count against you'))
    await buyer.wrapper.find(byTestId('deal-cancel')).trigger('click')
    await flushPromises()
    expect(document.body.textContent).toContain('It does not count against you')
    buyer.wrapper.unmount()
    document.body.innerHTML = ''
    const seller = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ status: 'cancelled', cancelled_for_price: true })] })
    await vi.waitFor(() => expect(seller.wrapper.find(byTestId('deal-cancelled-by')).text()).toContain('It counts as yours'))
  })

  it('warns the buyer that the price is not the agreed one', async () => {
    const { wrapper } = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ role: 'buyer', accepted_price: '3500.00' })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-price-changed')).exists()).toBe(true))
    expect(wrapper.text()).toContain('Reserved at')
    expect(wrapper.find(byTestId('deal-price-changed')).text().replace(/\s/g, ' ')).toContain('agreed on RUB 3,500.00, but the seller reserved at RUB 3,800.00')
  })

  it('shows the contact; the seller confirms the hand-over and waits for the buyer', async () => {
    let confirmed = false
    const { wrapper } = await mountAt('/deals/9', {
      'GET /api/v1/deals/9': () => [200, deal()],
      'POST /api/v1/deals/9/confirm': () => {
        confirmed = true
        return [200, deal({ seller_confirmed_at: '2026-12-20T12:00:00Z', autoconfirm_at: '2026-12-27T12:00:00Z' })]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-contact')).exists()).toBe(true))
    expect(wrapper.find(byTestId('deal-contact')).attributes('href')).toBe('https://t.me/clara')
    expect(wrapper.find(byTestId('deal-confirm')).text()).toBe('I handed it over')
    await wrapper.find(byTestId('deal-confirm')).trigger('click')
    await flushPromises()
    expect(confirmed).toBe(true)
    expect(wrapper.find(byTestId('deal-status')).text()).toBe('Reserved')
    expect(wrapper.find(byTestId('deal-waiting')).text()).toContain('Dec 27, 2026')
    expect(wrapper.find(byTestId('deal-confirm')).exists()).toBe(false)
  })

  it('asks the buyer to confirm what the seller confirmed, then completes', async () => {
    const { wrapper } = await mountAt('/deals/9', {
      'GET /api/v1/deals/9': () => [200, deal({ role: 'buyer', seller_confirmed_at: '2026-12-20T12:00:00Z', autoconfirm_at: '2026-12-27T12:00:00Z' })],
      'POST /api/v1/deals/9/confirm': () => [200, deal({ role: 'buyer', status: 'completed', seller_confirmed_at: '2026-12-20T12:00:00Z', buyer_confirmed_at: '2026-12-21T12:00:00Z' })],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-their-confirm')).exists()).toBe(true))
    expect(wrapper.find(byTestId('deal-confirm')).text()).toBe('I received it')
    await wrapper.find(byTestId('deal-confirm')).trigger('click')
    await flushPromises()
    expect(wrapper.find(byTestId('deal-status')).text()).toBe('Completed')
    expect(wrapper.find(byTestId('review-send')).exists()).toBe(true)
    expect(wrapper.find(byTestId('deal-auto')).exists()).toBe(false)
  })

  it('marks a deal that completed on one side’s word', async () => {
    const { wrapper } = await mountAt('/deals/9', {
      'GET /api/v1/deals/9': () => [200, deal({ status: 'completed', auto_completed: true, seller_confirmed_at: '2026-12-20T12:00:00Z' })],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-auto')).text()).toBe('Completed automatically'))
  })

  it('sends a review once the deal is completed', async () => {
    let review: unknown
    const { wrapper } = await mountAt('/deals/9', {
      'GET /api/v1/deals/9': () => [200, deal({ status: 'completed', role: 'buyer' })],
      'POST /api/v1/deals/9/review': ({ body }) => {
        review = body
        return [201]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('review-verdict')).exists()).toBe(true))
    await wrapper.find(byTestId('review-verdict')).findAll('button')[0]!.trigger('click')
    await wrapper.find(`${byTestId('review-text')} textarea`).setValue('Quick and friendly')
    await wrapper.find(byTestId('review-send')).trigger('click')
    await flushPromises()
    expect(review).toEqual({ positive: true, text: 'Quick and friendly' })
  })

  it('hides the contact once the reservation is cancelled', async () => {
    const { wrapper } = await mountAt('/deals/9', { 'GET /api/v1/deals/9': () => [200, deal({ status: 'cancelled', contact: null, cancelled_by_me: true })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deal-status')).text()).toBe('Cancelled'))
    expect(wrapper.find(byTestId('deal-cancelled-by')).text()).toBe('Cancelled by you')
    expect(wrapper.find(byTestId('deal-contact')).exists()).toBe(false)
    expect(wrapper.find(byTestId('deal-confirm')).exists()).toBe(false)
  })

  it('offers the waitlist on someone else’s reserved listing', async () => {
    let joined = false
    const { wrapper } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { status: 'reserved' })],
      'PUT /api/v1/listings/5/waitlist': () => {
        joined = true
        return [204]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('waitlist')).exists()).toBe(true))
    await wrapper.find(byTestId('waitlist')).trigger('click')
    await flushPromises()
    expect(joined).toBe(true)
    expect(wrapper.find(byTestId('waitlist')).text()).toBe('Stop waiting')
  })
})
