import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from './App.vue'
import type { ChatMessage, Community, Conversation, Member } from './api/types'
import { i18n } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import { fakeApi, fakeListing, fakeTrust, type FakeApiOptions, type Route } from './test/fakeApi'

// DESIGN §2 "Identity and anti-scraping", as the SPA shows it.

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, routes: Record<string, Route>, opts: FakeApiOptions = {}) {
  const fake = fakeApi({ currency: 'EUR', routes, ...opts })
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

const hiddenSeller = { id: 1, display_name: null, avatar_url: null, trust: fakeTrust({ deals: 0, rating: null, positive: 0, newcomer: true }) }

describe('identity privacy', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('shows a hidden seller as a trust card, without name or initials', async () => {
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5, { seller: hiddenSeller })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-seller')).exists()).toBe(true))
    const seller = wrapper.find(byTestId('listing-seller'))
    expect(seller.text()).toContain('Seller')
    expect(seller.find(byTestId('anonymous-avatar')).exists()).toBe(true)
    expect(seller.find(byTestId('trust-newcomer')).exists()).toBe(true)
    expect(seller.find(byTestId('trust-no-deals')).exists()).toBe(true)
    expect(seller.find(byTestId('trust-rating')).exists()).toBe(false)
    expect(seller.find(byTestId('identity-hidden')).exists()).toBe(true)
  })

  it('shows the name once it is visible, and the track record on feed cards otherwise', async () => {
    const { wrapper } = await mountAt('/', {
      'GET /api/v1/listings': () => [
        200,
        {
          listings: [
            fakeListing(1, { seller: { id: 9, display_name: 'Anna K.', avatar_url: null, trust: fakeTrust() } }),
            fakeListing(2, { seller: { ...hiddenSeller, trust: fakeTrust({ deals: 5, newcomer: false }) } }),
            fakeListing(3, { seller: hiddenSeller }),
          ],
          next_cursor: null,
        },
      ],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('listing-card'))).toHaveLength(3))
    const cards = wrapper.findAll(byTestId('listing-card')).map((c) => c.text())
    expect(cards[0]).toContain('Anna K.')
    expect(cards[1]).toContain('5 deals')
    expect(cards[2]).toContain('Joined recently')
  })

  it('warns about risky patterns in the counterpart’s messages', async () => {
    const conv: Conversation = {
      id: 3,
      listing: { id: 5, title: 'Phone', status: 'active', price_type: 'fixed', price_amount: '100.00', currency: 'EUR', cover_url: null },
      counterpart: hiddenSeller,
      role: 'buyer',
      last_message: { body: 'hi', offer_amount: null, mine: false },
      unread: 0,
      last_message_at: '2026-12-20T10:00:00Z',
      buyer_id: 2,
    }
    const msg = (id: number, extra: Partial<ChatMessage>): ChatMessage => ({
      id,
      author_id: 1,
      mine: false,
      body: `m${id}`,
      offer_amount: null,
      created_at: '2026-12-20T10:00:00Z',
      read_at: null,
      ...extra,
    })
    const { wrapper } = await mountAt('/conversations/3', {
      'GET /api/v1/conversations/3': () => [200, conv],
      'GET /api/v1/conversations/3/messages': () => [
        200,
        { messages: [msg(2, { warnings: ['prepayment', 'phone', 'messenger'] }), msg(1, { body: 'hello' })], next_cursor: null },
      ],
    })
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('message'))).toHaveLength(2))
    const warnings = wrapper.findAll(byTestId('message-warning'))
    expect(warnings).toHaveLength(1)
    expect(warnings[0]!.text()).toContain('prepayment')
    expect(warnings[0]!.text()).toMatch(/item\. Talk here/) // sentences are separated
    // "phone" and "messenger" share one sentence.
    expect(warnings[0]!.text().match(/until the item is reserved/g)).toHaveLength(1)
    expect(wrapper.find(byTestId('chat-listing')).text()).toContain('Seller')
    expect(wrapper.find(byTestId('reserve')).exists()).toBe(false)
  })

  it('edits the display name and gates the avatar switch on a Telegram photo', async () => {
    const { wrapper, fake } = await mountAt('/settings', {})
    await vi.waitFor(() => expect(wrapper.find(byTestId('display-name')).exists()).toBe(true))
    expect(wrapper.find(byTestId('avatar-consent')).find('input').attributes('disabled')).toBeDefined()

    const input = wrapper.find(byTestId('display-name')).find('input')
    await input.setValue('  Bo   R.  ')
    await wrapper.find(byTestId('save-name')).trigger('click')
    await flushPromises()
    expect(fake.calls.find((c) => c.method === 'PATCH' && c.path === '/api/v1/me')?.body).toEqual({ display_name: 'Bo R.' })
    expect(wrapper.find(byTestId('account-name')).text()).toBe('Bo R.')

    await input.setValue('')
    await flushPromises()
    expect(wrapper.find(byTestId('save-name')).exists()).toBe(false)
  })

  it('turns the photo switch off for good when the photo is gone', async () => {
    const me = { id: 2, tg_id: 100002, tg_username: null, display_name: 'Boris', name_custom: true, avatar_url: null, avatar_consent: false, preferred_currency: 'EUR', language: 'en', bot_started: true, is_admin: false, created_at: '' }
    let photo = true
    const { wrapper } = await mountAt('/settings', {
      'GET /api/v1/me': () => [200, { ...me, has_telegram_photo: photo }],
      'PATCH /api/v1/me': () => ((photo = false), [422, { error: { code: 'validation_failed', message: 'x' } }]),
    })
    const box = () => wrapper.find(byTestId('avatar-consent')).find('input')
    await vi.waitFor(() => expect(box().exists()).toBe(true))
    expect(box().attributes('disabled')).toBeUndefined()
    await box().setValue(true)
    await flushPromises()
    expect(wrapper.text()).toContain('The photo could not be loaded from Telegram.')
    expect(box().attributes('disabled')).toBeDefined()
    expect(wrapper.text()).toContain('Telegram shows us no photo')
  })

  it('tells ordinary members why they see only part of the tree', async () => {
    const community: Community = {
      id: 7,
      slug: 'maple',
      title: 'Maple House',
      description: '',
      invite_policy: 'members',
      invite_quota: false,
      member_count: 12,
      created_at: '2026-01-01T00:00:00Z',
      membership: { role: 'member', status: 'active', joined_at: '2026-01-02T00:00:00Z' },
    }
    const member = (id: number, name: string, by: number | null): Member => ({
      user_id: id,
      display_name: name,
      avatar_url: null,
      role: 'member',
      status: 'active',
      invited_by: by,
      invite_uid: null,
      joined_at: `2026-01-0${id}T00:00:00Z`,
    })
    const { wrapper } = await mountAt('/communities/7', {
      'GET /api/v1/communities/7': () => [200, community],
      'GET /api/v1/communities/7/members': () => [200, { members: [member(1, 'Anna K.', null), member(2, 'Boris', 1), member(3, 'Clara', 2)] }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('member-tree')).exists()).toBe(true))
    expect(wrapper.find(byTestId('members-near-hint')).exists()).toBe(true)
  })

  it('shows who vouched and how the invitees behave, as numbers', async () => {
    const seller = { ...hiddenSeller, trust: fakeTrust({ voucher: { deals: 15, rating: 95 }, invitees: { count: 4, deals: 12, violations: 1 } }) }
    const { wrapper } = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5, { seller })] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('trust-voucher')).exists()).toBe(true))
    expect(wrapper.find(byTestId('trust-voucher')).text()).toBe('Vouched for by a member with 15 deals, 95% positive')
    expect(wrapper.find(byTestId('trust-invitees')).text()).toBe('Brought in 4 people, their deals: 12, 1 violation')
  })

  it('shows the invite quota and blocks new links when it is spent', async () => {
    const community: Community = {
      id: 7,
      slug: 'maple',
      title: 'Maple House',
      description: '',
      invite_policy: 'members',
      invite_quota: true,
      member_count: 60,
      created_at: '2026-01-01T00:00:00Z',
      membership: { role: 'member', status: 'active', joined_at: '2026-01-02T00:00:00Z' },
      invites: { allowance: 3, used: 3, left: 0, next_at: '2027-01-05T00:00:00Z' },
    }
    const { wrapper } = await mountAt('/communities/7?tab=invites', {
      'GET /api/v1/communities/7': () => [200, community],
      'GET /api/v1/communities/7/invites': () => [200, { invites: [] }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('invite-quota')).exists()).toBe(true))
    expect(wrapper.find(byTestId('invite-quota')).text()).toContain('Invites left: 0 of 3')
    expect(wrapper.find(byTestId('invite-quota')).text()).toContain('2027')
    expect(wrapper.find(byTestId('create-invite')).attributes('disabled')).toBeDefined()
  })
})
