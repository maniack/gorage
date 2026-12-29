import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import type { Community, Profile, Report } from '../api/types'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, fakeListing, fakeTrust, type FakeApiOptions, type Route } from '../test/fakeApi'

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

const community: Community = {
  id: 7,
  slug: 'maple-house',
  title: 'Maple House',
  description: '',
  invite_policy: 'members',
  invite_quota: false,
  member_count: 4,
  created_at: '',
  membership: { role: 'moderator', status: 'active', joined_at: '' },
}

const report: Report = {
  id: 11,
  target_type: 'listing',
  target_id: 5,
  reason: 'Photos are from a shop',
  status: 'open',
  created_at: '2026-12-20T10:00:00Z',
  resolved_at: null,
  reporter: { id: 3, display_name: 'Clara', avatar_url: null },
  resolver_name: null,
  listing: { title: 'Cheap iPhone', status: 'active', seller_id: 2, seller_name: 'Boris' },
  user: null,
  member_status: 'active',
  member_role: 'member',
  photo_matches: [{ listing_id: 4, title: 'My iPhone', seller_id: 3, seller_name: 'Clara', distance: 1 }],
}

describe('moderation', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('offers a retry when the reports cannot be loaded', async () => {
    let status = 500
    const { wrapper } = await mountAt('/communities/7?tab=moderation', {
      'GET /api/v1/communities/7': () => [200, community],
      'GET /api/v1/communities/7/members': () => [200, { members: [] }],
      'GET /api/v1/communities/7/reports?status=open': () => (status === 200 ? [200, { reports: [report] }] : [status, { error: { code: 'internal', message: 'x' } }]),
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('load-failed')).exists()).toBe(true))
    status = 200
    await wrapper.find(byTestId('load-retry')).trigger('click')
    await vi.waitFor(() => expect(wrapper.findAll(byTestId('report'))).toHaveLength(1))
  })

  it('reports a listing to the chosen community', async () => {
    let sent: unknown
    const { wrapper } = await mountAt('/listings/5', {
      'GET /api/v1/listings/5': () => [200, fakeListing(5, { communities: [{ id: 7, title: 'Maple House' }, { id: 8, title: 'Old Friends' }] })],
      'POST /api/v1/reports': ({ body }) => {
        sent = body
        return [201, { id: 1, community_id: 7 }]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('listing-more')).exists()).toBe(true))
    await wrapper.find(byTestId('listing-more')).trigger('click')
    await flushPromises()
    ;(document.querySelector(byTestId('report-listing')) as HTMLElement).click()
    await flushPromises()
    const reason = document.querySelector(`${byTestId('report-reason')} textarea`) as HTMLTextAreaElement
    reason.value = 'Looks like a scam'
    reason.dispatchEvent(new Event('input'))
    await flushPromises()
    ;(document.querySelector(byTestId('report-send')) as HTMLElement).click()
    await vi.waitFor(() => expect(sent).toEqual({ target_type: 'listing', target_id: 5, reason: 'Looks like a scam', community_id: 7 }))
  })

  it('shows the queue with photo matches and hides a listing', async () => {
    let resolved: unknown
    const { wrapper } = await mountAt('/communities/7?tab=moderation', {
      'GET /api/v1/communities/7': () => [200, community],
      'GET /api/v1/communities/7/members': () => [200, { members: [] }],
      'GET /api/v1/communities/7/reports?status=open': () => [200, { reports: [report] }],
      'PATCH /api/v1/reports/11': ({ body }) => {
        resolved = body
        return [204]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('report')).exists()).toBe(true))
    expect(wrapper.find(byTestId('report-reason-text')).text()).toBe('Photos are from a shop')
    expect(wrapper.find(byTestId('photo-matches')).text()).toContain('My iPhone')
    await wrapper.find(byTestId('action-hide')).trigger('click')
    await flushPromises()
    // The decision asks for the reason the journal publishes.
    const reason = document.querySelector(`${byTestId('mod-reason')} textarea`) as HTMLTextAreaElement
    reason.value = '  Photos from a shop website '
    reason.dispatchEvent(new Event('input'))
    ;(document.querySelector(byTestId('confirm-mod-action')) as HTMLElement).click()
    await flushPromises()
    expect(resolved).toEqual({ action: 'hide_listing', cascade: false, reason: 'Photos from a shop website' })
  })

  it('warns a member with a reason, and takes a warning back', async () => {
    const sent: unknown[] = []
    let warnings = [{ id: 7, reason: 'late', community: 'Maple House', created_at: '2026-12-20T10:00:00Z', withdrawable: true }]
    const { wrapper } = await mountAt('/users/5', {
      'GET /api/v1/users/5': () => [200, { id: 5, display_name: 'Clara', avatar_url: null, trust: fakeTrust(), member_since: '2026-01-01T00:00:00Z', banned: false, deals_as_seller: 0, deals_as_buyer: 0, positive: 0, negative: 0, reviews: [] }],
      'GET /api/v1/users/5/warnings': () => [200, { warnings, can_warn_in: [{ id: 3, title: 'Maple House' }], can_warn_on_server: false }],
      'POST /api/v1/users/5/warnings': ({ body }) => (sent.push(body), [204]),
      'DELETE /api/v1/warnings/7': () => ((warnings = []), [204]),
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('warning')).text()).toContain('late'))
    await wrapper.find(byTestId('warn')).trigger('click')
    await flushPromises()
    const confirm = document.querySelector(byTestId('warn-confirm')) as HTMLButtonElement
    expect(confirm.disabled).toBe(true)
    const why = document.querySelector(`${byTestId('warn-reason')} textarea`) as HTMLTextAreaElement
    why.value = ' rude '
    why.dispatchEvent(new Event('input'))
    await flushPromises()
    confirm.click()
    await vi.waitFor(() => expect(sent).toEqual([{ reason: 'rude', community_id: 3 }]))
    await flushPromises()
    await wrapper.find(byTestId('warning-withdraw')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('warning')).exists()).toBe(false))
  })

  it('explains the mark to an administrator', async () => {
    const routes = {
      'GET /api/v1/users/5': () => [200, { id: 5, display_name: 'Clara', avatar_url: null, trust: fakeTrust(), member_since: '2026-01-01T00:00:00Z', banned: false, deals_as_seller: 0, deals_as_buyer: 0, positive: 0, negative: 0, reviews: [] }] as [number, unknown],
      'GET /api/v1/users/5/mark': () => [200, { marked: true, opted_out: false, total: 62.5, threshold: 60, points: { deals: 70, warnings: -7.5 } }] as [number, unknown],
    }
    const { wrapper } = await mountAt('/users/5', routes, { admin: true })
    await vi.waitFor(() => expect(wrapper.find(byTestId('mark')).exists()).toBe(true))
    const text = wrapper.find(byTestId('mark')).text()
    expect(text).toContain('+70')
    expect(text).toContain('−7.5')
    expect(text).not.toContain('Bad reviews')
    expect(wrapper.find(byTestId('mark-total')).text()).toContain('62.5')
  })

  it('shows nothing about warnings to those who have no say', async () => {
    const { wrapper } = await mountAt('/users/5', {
      'GET /api/v1/users/5': () => [200, { id: 5, display_name: 'Clara', avatar_url: null, trust: fakeTrust(), member_since: '2026-01-01T00:00:00Z', banned: false, deals_as_seller: 0, deals_as_buyer: 0, positive: 0, negative: 0, reviews: [] }],
      'GET /api/v1/users/5/warnings': () => [200, { warnings: [], can_warn_in: [], can_warn_on_server: false }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('report-user')).exists()).toBe(true))
    await flushPromises()
    expect(wrapper.find(byTestId('warnings')).exists()).toBe(false)
  })

  it('lets only instance admins ban', async () => {
    const profile: Profile = {
      id: 2,
      display_name: 'Boris',
      avatar_url: null,
      trust: fakeTrust(),
      member_since: '2026-01-01T00:00:00Z',
      banned: false,
      deals_as_seller: 0,
      deals_as_buyer: 0,
      positive: 0,
      negative: 0,
      reviews: [],
    }
    const routes = { 'GET /api/v1/users/5': () => [200, { ...profile, id: 5 }] as [number, unknown] }
    const member = await mountAt('/users/5', routes)
    await vi.waitFor(() => expect(member.wrapper.find(byTestId('report-user')).exists()).toBe(true))
    expect(member.wrapper.find(byTestId('ban')).exists()).toBe(false)
    member.wrapper.unmount()
    document.body.innerHTML = ''

    let banned: unknown
    const admin = await mountAt('/users/5', { ...routes, 'PUT /api/v1/users/5/ban': ({ body }) => ((banned = body), [204]) }, { admin: true })
    await vi.waitFor(() => expect(admin.wrapper.find(byTestId('ban')).exists()).toBe(true))
    await admin.wrapper.find(byTestId('ban')).trigger('click')
    await flushPromises()
    const confirm = document.querySelector(byTestId('ban-confirm')) as HTMLButtonElement
    expect(confirm.disabled).toBe(true) // not without a reason
    const why = document.querySelector(`${byTestId('ban-reason-input')} textarea`) as HTMLTextAreaElement
    why.value = ' fraud '
    why.dispatchEvent(new Event('input'))
    await flushPromises()
    confirm.click()
    await flushPromises()
    expect(banned).toEqual({ reason: 'fraud' })
    expect(admin.wrapper.find(byTestId('profile-banned')).exists()).toBe(true)
  })
})
