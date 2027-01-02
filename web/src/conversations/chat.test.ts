import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from '../App.vue'
import type { ChatMessage, Conversation } from '../api/types'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { RECONNECTED, useLiveStore } from '../stores/live'
import { fakeApi, fakeListing, fakeTrust, type Route } from '../test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, routes: Record<string, Route>, width = 1280) {
  const fake = fakeApi({ currency: 'EUR', routes })
  localStorage.setItem('gorage.session', 'stored')
  window.innerWidth = width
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

const conv = (extra: Partial<Conversation> = {}): Conversation => ({
  id: 3,
  listing: { id: 5, title: 'Oak chairs', status: 'active', price_type: 'negotiable', price_amount: '4000.00', currency: 'RUB', cover_url: null },
  counterpart: { id: 1, display_name: 'Anna Admin', avatar_url: null },
  role: 'buyer',
  last_message: { body: 'hi', offer_amount: null, mine: true },
  unread: 0,
  last_message_at: '2026-12-20T10:00:00Z',
  buyer_id: 2,
  ...extra,
})

const msg = (id: number, extra: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  author_id: 2,
  mine: true,
  body: `m${id}`,
  offer_amount: null,
  created_at: '2026-12-20T10:00:00Z',
  read_at: null,
  ...extra,
})

describe('chat', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('shows the unread badge in the bottom bar on phones', async () => {
    const { wrapper } = await mountAt('/', { 'GET /api/v1/conversations': () => [200, { conversations: [conv({ unread: 2 }), conv({ id: 4, unread: 1 })] }] }, 390)
    await vi.waitFor(() => expect(wrapper.find(`${byTestId('bottom-nav')} ${byTestId('nav-unread')}`).text()).toBe('3'))
  })

  it('does not cover the send button with the floating one on phones', async () => {
    const { wrapper, router } = await mountAt('/conversations', { 'GET /api/v1/conversations/3': () => [200, conv()], 'GET /api/v1/conversations/3/messages': () => [200, { messages: [], next_cursor: null }] }, 390)
    expect(wrapper.find(byTestId('post-listing-fab')).exists()).toBe(true)
    await router.push('/conversations/3')
    await waitForRoute(router, 'conversation')
    expect(wrapper.find(byTestId('post-listing-fab')).exists()).toBe(false)
  })

  it('offers a retry when the inbox cannot be loaded', async () => {
    let status = 500
    const { wrapper } = await mountAt('/conversations', {
      'GET /api/v1/conversations': () => (status === 200 ? [200, { conversations: [conv()] }] : [status, { error: { code: 'internal', message: 'x' } }]),
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('load-failed')).exists()).toBe(true))
    expect(wrapper.find('.v-main .v-progress-linear').exists()).toBe(false)

    status = 200
    await wrapper.find(byTestId('load-retry')).trigger('click')
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('conversation-item'))).toHaveLength(1))
    expect(wrapper.find(byTestId('load-failed')).exists()).toBe(false)
  })

  it('catches up with the badge and the open chat after a lost connection', async () => {
    let missed = false
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations': () => [200, { conversations: [conv({ id: 4, unread: missed ? 5 : 0 })] }],
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: missed ? [msg(2, { body: 'missed one' }), msg(1)] : [msg(1)], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message'))).toHaveLength(1))
    missed = true
    useLiveStore().dispatch({ event: RECONNECTED, data: 'null' })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message'))).toHaveLength(2))
    await vi.waitFor(() => expect(wrapper.find(byTestId('nav-unread')).text()).toContain('5'))
  })

  it('leaves no hidden gap when more was missed than fits a page', async () => {
    let missed = false
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => [200, missed ? { messages: [msg(9), msg(8)], next_cursor: 'c8' } : { messages: [msg(1)], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message'))).toHaveLength(1))
    missed = true
    useLiveStore().dispatch({ event: RECONNECTED, data: 'null' })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message')).map((m) => m.text().slice(0, 2))).toEqual(['m8', 'm9']))
  })

  it('keeps the loaded inbox when a refresh fails', async () => {
    let status = 200
    const { wrapper } = await mountAt('/conversations', {
      'GET /api/v1/conversations': () => (status === 200 ? [200, { conversations: [conv()] }] : [status, { error: { code: 'internal', message: 'x' } }]),
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('conversation-item'))).toHaveLength(1))
    status = 500
    useLiveStore().dispatch({ event: 'message', data: '{}' })
    await flushPromises()
    expect(wrapper.findAll(byTestId('conversation-item'))).toHaveLength(1)
    expect(wrapper.find(byTestId('load-failed')).exists()).toBe(false)
  })

  it('starts a conversation with “I want it” and opens the chat', async () => {
    let posted: unknown
    const { wrapper, router } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { price_type: 'negotiable' })],
      'POST /api/v1/listings/5/conversations': ({ body }) => {
        posted = body
        return [201, { conversation_id: 3, message: msg(1) }]
      },
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [msg(1)], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('want')).exists()).toBe(true))
    await wrapper.find(byTestId('want')).trigger('click')
    await flushPromises()
    expect((document.querySelector(`${byTestId('start-message')} textarea`) as HTMLTextAreaElement).value).toContain("I'd like to take it")
    ;(document.querySelector(byTestId('start-send')) as HTMLElement).click()
    await waitForRoute(router, 'conversation')
    expect(posted).toEqual({ body: "Hi! I'd like to take it. When could I pick it up?" })
  })

  it.each(['3500.50', '3500,50'])('sends an offer typed as %s as a decimal string', async (typed) => {
    let posted: unknown
    const { wrapper } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { price_type: 'negotiable' })],
      'POST /api/v1/listings/5/conversations': ({ body }) => {
        posted = body
        return [201, { conversation_id: 3, message: msg(1) }]
      },
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('offer')).exists()).toBe(true))
    await wrapper.find(byTestId('offer')).trigger('click')
    await flushPromises()
    const input = document.querySelector(`${byTestId('start-amount')} input`) as HTMLInputElement
    input.value = typed
    input.dispatchEvent(new Event('input'))
    await flushPromises()
    ;(document.querySelector(byTestId('start-send')) as HTMLElement).click()
    await vi.waitFor(() => expect(posted).toEqual({ body: '', offer_amount: '3500.50' }))
  })

  it('offers no bargaining at a fixed price', async () => {
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5, { price_type: 'fixed' })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('want')).exists()).toBe(true))
    expect(wrapper.find(byTestId('offer')).exists()).toBe(false)
    wrapper.unmount()
    const chat = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv({ listing: { ...conv().listing, price_type: 'fixed' } })],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [], next_cursor: null }],
    })
    await vi.waitFor(() => expect(chat.wrapper.find(byTestId('composer')).exists()).toBe(true))
    expect(chat.wrapper.find(byTestId('offer-toggle')).exists()).toBe(false)
  })

  it('links to an existing chat instead of starting another', async () => {
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5, { conversation_id: 3 })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('open-chat')).exists()).toBe(true))
    expect(wrapper.find(byTestId('want')).exists()).toBe(false)
  })

  it('shows messages, sends on Enter and picks up live messages', async () => {
    let n = 0
    const sent: unknown[] = []
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => {
        n++
        const page = [msg(2, { mine: false, body: '', offer_amount: '3800', author_id: 1 }), msg(1)]
        return [200, { messages: n === 1 ? page : [msg(4, { mine: false, body: 'deal?', author_id: 1 }), ...page], next_cursor: null }]
      },
      'POST /api/v1/conversations/3/messages': ({ body }) => {
        sent.push(body)
        return [201, msg(3, { body: (body as { body: string }).body })]
      },
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message'))).toHaveLength(2))
    const texts = wrapper.findAll(byTestId('message')).map((m) => m.text())
    expect(texts[0]).toContain('m1')
    expect(wrapper.find(byTestId('message-offer')).text().replace(/\s/g, ' ')).toContain('Offer: RUB 3,800.00')

    const composer = wrapper.find(`${byTestId('composer')} textarea`)
    await composer.setValue('see you at 10')
    await composer.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(sent).toEqual([{ body: 'see you at 10' }])
    expect(wrapper.findAll(byTestId('message')).at(-1)!.text()).toContain('see you at 10')

    useLiveStore().dispatch({ event: 'message', data: JSON.stringify({ conversation_id: 3, message_id: 4 }) })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message')).at(-1)!.text()).toContain('deal?'))
  })

  it('accepts only the last offer of the other side', async () => {
    let status = 409
    const offers = [msg(3, { mine: false, body: '', offer_amount: '3800' }), msg(2, { body: '', offer_amount: '3500' }), msg(1, { mine: false, body: '', offer_amount: '3900', accepted_at: '2026-12-20T10:00:00Z' })]
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv()],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: offers, next_cursor: null }],
      'POST /api/v1/conversations/3/messages/3/accept': () =>
        status === 200 ? [200, { ...offers[0], accepted_at: '2026-12-20T11:00:00Z' }] : [status, { error: { code: 'conflict', message: 'x' } }],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('offer-accept'))).toHaveLength(1))
    expect(wrapper.find(byTestId('offer-accepted')).exists()).toBe(false) // superseded
    expect(wrapper.findAll(byTestId('message'))[2]!.find(byTestId('offer-accept')).exists()).toBe(true)

    await wrapper.find(byTestId('offer-accept')).trigger('click')
    await vi.waitFor(() => expect(document.body.textContent).toContain('This offer is no longer open'))
    status = 200
    await wrapper.find(byTestId('offer-accept')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('offer-accepted')).exists()).toBe(true))
    expect(wrapper.find(byTestId('offer-accept')).exists()).toBe(false)
  })

  it.each([
    ['my own offer', { mine: true }, 'active'],
    ['a reserved listing', { mine: false }, 'reserved'],
  ] as const)('does not offer to accept: %s', async (_, extra, status) => {
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv({ listing: { ...conv().listing, status } })],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [msg(1, { ...extra, offer_amount: '3800' })], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('message-offer')).exists()).toBe(true))
    expect(wrapper.find(byTestId('offer-accept')).exists()).toBe(false)
  })

  it('shows an erased message, and no composer when the other side is gone', async () => {
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv({ closed: true })],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [msg(1, { mine: false, body: '', erased: true })], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('message-erased')).exists()).toBe(true))
    expect(wrapper.find(byTestId('chat-closed')).exists()).toBe(true)
    expect(wrapper.find(byTestId('composer')).exists()).toBe(false)
  })

  it('shows the mark of an experienced partner', async () => {
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv({ counterpart: { id: 1, display_name: 'Anna', avatar_url: null, trust: fakeTrust({ experienced: true }) } })],
      'GET /api/v1/conversations/3/messages': () => [200, { messages: [], next_cursor: null }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('experienced')).exists()).toBe(true))
  })

  it('shows the unread count in the navigation', async () => {
    const { wrapper } = await mountAt('/', { 'GET /api/v1/conversations': () => [200, { conversations: [conv({ unread: 2 }), conv({ id: 4, unread: 1 })] }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('nav-unread')).text()).toBe('3'))
  })
})
