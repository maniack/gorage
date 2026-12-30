import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from './App.vue'
import type { Community, Journal, Member } from './api/types'
import { i18n } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import { fakeApi, fakeListing, fakeTrust, type Route } from './test/fakeApi'

// Step 11c: transparency without personal data.

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, routes: Record<string, Route>) {
  fakeApi({ currency: 'EUR', routes })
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
  return wrapper
}

const community = (role: 'member' | 'owner' = 'member'): Community => ({
  id: 7,
  slug: 'maple-house',
  title: 'Maple House',
  description: '',
  invite_policy: 'members',
  invite_quota: false,
  member_count: 4,
  created_at: '2026-01-01T00:00:00Z',
  membership: { role, status: 'active', joined_at: '2026-01-01T00:00:00Z' },
})

const journal = (verified: boolean): Journal => ({
  verified,
  entries: [
    {
      id: 2,
      action: 'member_suspended',
      reason: 'Asked for prepayment',
      target: { kind: 'member', deals: 0, rating: null, since: '2026-12-01T00:00:00Z', invitees: 2 },
      created_at: '2026-12-20T10:00:00Z',
      hash: 'ab',
    },
    {
      id: 1,
      action: 'listing_hidden',
      reason: '',
      target: { kind: 'listing', deals: 4, rating: 75, since: '2026-02-01T00:00:00Z', invitees: 0 },
      created_at: '2026-12-19T10:00:00Z',
      hash: 'cd',
    },
  ],
})

describe('transparency', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('shows the moderation journal to members, in numbers only', async () => {
    const w = await mountAt('/communities/7?tab=journal', {
      'GET /api/v1/communities/7': () => [200, community()],
      'GET /api/v1/communities/7/journal': () => [200, journal(true)],
    })
    await vi.waitFor(() => expect(w.find(byTestId('journal-entries')).exists()).toBe(true))
    expect(w.find(byTestId('journal-verified')).text()).toContain('intact')
    const text = w.find(byTestId('journal-entries')).text()
    expect(text).toContain('Member suspended')
    expect(text).toContain('Member: no deals yet, on the service since Dec 1, 2026, together with 2 invitees')
    expect(text).toContain('«Asked for prepayment»')
    expect(text).toContain('Seller: 4 deals, 75% positive')
    expect(text).toContain('«No reason given»')
  })

  it('warns when the journal does not verify', async () => {
    const w = await mountAt('/communities/7?tab=journal', {
      'GET /api/v1/communities/7': () => [200, community()],
      'GET /api/v1/communities/7/journal': () => [200, journal(false)],
    })
    await vi.waitFor(() => expect(w.find(byTestId('journal-verified')).text()).toContain('does not verify'))
  })

  it('asks a moderator for the reason when reinstating a member', async () => {
    let patched: unknown
    const members: Member[] = [
      { user_id: 2, display_name: 'Boris', avatar_url: null, role: 'owner', status: 'active', invited_by: null, invite_uid: null, joined_at: '2026-01-01T00:00:00Z' },
      { user_id: 3, display_name: 'Clara', avatar_url: null, role: 'member', status: 'suspended', invited_by: 2, invite_uid: null, joined_at: '2026-01-02T00:00:00Z' },
    ]
    const w = await mountAt('/communities/7', {
      'GET /api/v1/communities/7': () => [200, community('owner')],
      'GET /api/v1/communities/7/members': () => [200, { members }],
      'PATCH /api/v1/communities/7/members/3': ({ body }) => {
        patched = body
        return [200, { member: { role: 'member', status: 'active', joined_at: '2026-01-02T00:00:00Z' }, cascaded: [] }]
      },
    })
    await vi.waitFor(() => expect(w.find(byTestId('member-tree')).exists()).toBe(true))
    await w.findAll(byTestId('member'))[1]!.find(byTestId('member-actions')).trigger('click')
    await flushPromises()
    ;(document.querySelector(byTestId('action-reinstate')) as HTMLElement).click()
    await flushPromises()
    const reason = document.querySelector(`${byTestId('member-reason')} textarea`) as HTMLTextAreaElement
    reason.value = 'Appeal accepted'
    reason.dispatchEvent(new Event('input'))
    ;(document.querySelector(byTestId('confirm-suspend')) as HTMLElement).click()
    await flushPromises()
    expect(patched).toEqual({ status: 'active', reason: 'Appeal accepted' })
  })

  it('shows the own-photos badge, tenure and cancellations on a listing', async () => {
    const trust = fakeTrust({ tenure: { community: 'Maple House', since: '2026-03-01T00:00:00Z' }, cancelled: 2, reservations: 4, auto_deals: 1 })
    const w = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { own_photos: true, seller: { id: 1, display_name: null, avatar_url: null, trust } })],
    })
    await vi.waitFor(() => expect(w.find(byTestId('own-photos')).exists()).toBe(true))
    expect(w.find(byTestId('trust-tenure')).text()).toBe('In Maple House since Mar 1, 2026')
    expect(w.find(byTestId('trust-cancelled')).text()).toBe('Cancelled reservations: 2 of 4')
    expect(w.find(byTestId('trust-cancelled')).find('.text-error').exists()).toBe(true) // half of them
    expect(w.find(byTestId('trust-auto')).text()).toBe('+1 unconfirmed')
  })

  it('has no badge or extra lines when there is nothing to show', async () => {
    const w = await mountAt('/listings/5', { 'GET /api/v1/listings/5': () => [200, fakeListing(5)] })
    await vi.waitFor(() => expect(w.find(byTestId('trust')).exists()).toBe(true))
    for (const id of ['own-photos', 'trust-tenure', 'trust-cancelled', 'trust-auto']) expect(w.find(byTestId(id)).exists()).toBe(false)
  })

  it('locks the editor of a reserved listing', async () => {
    const w = await mountAt('/listings/5/edit', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { is_mine: true, status: 'reserved' })],
      'GET /api/v1/communities': () => [200, { communities: [community()] }],
    })
    await vi.waitFor(() => expect(w.find(byTestId('editor-locked')).exists()).toBe(true))
    expect(w.find(byTestId('editor-title')).exists()).toBe(false)
  })

  it('tells a sold listing from a reserved one', async () => {
    const own = (status: 'reserved' | 'sold') => ({ 'GET /api/v1/listings/5': () => [200, fakeListing(5, { is_mine: true, status, deal_id: 9 })] as [number, unknown] })
    let w = await mountAt('/listings/5', own('sold'))
    await vi.waitFor(() => expect(w.find(byTestId('listing-locked')).text()).toBe('The item is sold, so the listing can no longer be edited.'))
    const html = w.html()
    expect(html.indexOf('listing-deal')).toBeGreaterThan(-1)
    expect(html.indexOf('listing-deal')).toBeLessThan(html.indexOf('delete-listing')) // the main action first
    w.unmount()
    w = await mountAt('/listings/5', own('reserved'))
    await vi.waitFor(() => expect(w.find(byTestId('listing-locked')).text()).toContain('If it is cancelled'))
    expect(w.find(byTestId('delete-listing')).exists()).toBe(false)
  })
})
