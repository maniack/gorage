import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, type Router } from 'vue-router'
import App from '../App.vue'
import type { Community, InvitePreview, Member } from '../api/types'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, type FakeApiOptions } from '../test/fakeApi'

let wrapper: VueWrapper | undefined

async function mountAt(path: string, api: FakeApiOptions, token: string | null = 'stored') {
  const fake = fakeApi({ currency: 'EUR', ...api })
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
  await vi.waitFor(() => expect(router.currentRoute.value.matched.length).toBeGreaterThan(0))
  await flushPromises()
  return { wrapper, router, fake }
}

const byTestId = (id: string) => `[data-testid="${id}"]`

async function waitForRoute(router: Router, name: string) {
  await vi.waitFor(() => expect(router.currentRoute.value.name).toBe(name))
  await flushPromises()
}

const community = (extra: Partial<Community> = {}): Community => ({
  id: 7,
  slug: 'maple-house',
  title: 'Maple House',
  description: 'Neighbours',
  invite_policy: 'members',
  invite_quota: false,
  member_count: 4,
  created_at: '2026-01-01T00:00:00Z',
  membership: { role: 'owner', status: 'active', joined_at: '2026-01-01T00:00:00Z' },
  ...extra,
})

// Boris (user id 2) owns the community in these tests.
const members: Member[] = [
  { user_id: 2, display_name: 'Boris', avatar_url: null, role: 'owner', status: 'active', invited_by: null, invite_uid: null, joined_at: '2026-01-01T00:00:00Z' },
  { user_id: 3, display_name: 'Clara', avatar_url: null, role: 'moderator', status: 'active', invited_by: 2, invite_uid: 'A1B2C3D4E5', joined_at: '2026-01-02T00:00:00Z' },
  { user_id: 4, display_name: 'Dmitry', avatar_url: null, role: 'member', status: 'active', invited_by: 3, invite_uid: null, joined_at: '2026-01-03T00:00:00Z' },
  { user_id: 6, display_name: 'Fyodor', avatar_url: null, role: 'member', status: 'pending', invited_by: 3, invite_uid: null, joined_at: '2026-01-04T00:00:00Z' },
]

describe('communities', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('lists my communities; only admins get the create button', async () => {
    const routes = { 'GET /api/v1/communities': () => [200, { communities: [community()] }] as [number, unknown] }
    const { wrapper } = await mountAt('/communities', { routes })
    expect(wrapper.findAll(byTestId('community-card')).map((c) => c.text())).toEqual([expect.stringContaining('Maple House')])
    expect(wrapper.find(byTestId('community-card')).text()).toContain('4 members')
    expect(wrapper.find(byTestId('new-community')).exists()).toBe(false)
    wrapper.unmount()
    document.body.innerHTML = ''

    const admin = await mountAt('/communities', { routes, admin: true })
    expect(admin.wrapper.find(byTestId('new-community')).exists()).toBe(true)
  })

  it('suspends everyone who came by an invite, after a confirmation', async () => {
    const { wrapper, fake } = await mountAt('/communities/7', {
      routes: {
        'GET /api/v1/communities/7': () => [200, community()],
        'GET /api/v1/communities/7/members': () => [200, { members }],
        'POST /api/v1/communities/7/invites/A1B2C3D4E5/suspend': () => [200, { suspended: [3, 4, 6] }],
      },
    })
    const click = async (id: string) => {
      ;(document.querySelector(byTestId(id)) as HTMLElement).click()
      await flushPromises()
    }
    await wrapper.find(byTestId('invite-actions')).trigger('click')
    await flushPromises()
    await click('action-suspend-invite')
    expect(document.querySelector(byTestId('suspend-invite-text'))!.textContent).toContain('3 in all')
    expect(fake.calls.some((c) => c.method === 'POST' && c.path.endsWith('/suspend'))).toBe(false)
    const reason = document.querySelector(`${byTestId('invite-reason')} textarea`) as HTMLTextAreaElement
    reason.value = ' spam '
    reason.dispatchEvent(new Event('input'))
    await click('confirm-suspend-invite')
    expect(fake.calls.find((c) => c.path.endsWith('/suspend'))).toMatchObject({ method: 'POST', body: { reason: 'spam' } })
  })

  it('offers an ordinary member no action on an invite', async () => {
    const { wrapper } = await mountAt('/communities/7', {
      routes: {
        'GET /api/v1/communities/7': () => [200, community({ membership: { role: 'member', status: 'active', joined_at: '' } })],
        'GET /api/v1/communities/7/members': () => [200, { members }],
      },
    })
    expect(wrapper.find(byTestId('invite-group')).exists()).toBe(true)
    expect(wrapper.find(byTestId('invite-actions')).exists()).toBe(false)
  })

  it('shows the owner the invitation tree, pending members and settings', async () => {
    const { wrapper, fake } = await mountAt('/communities/7', {
      routes: {
        'GET /api/v1/communities/7': () => [200, community()],
        'GET /api/v1/communities/7/members': () => [200, { members }],
        'PATCH /api/v1/communities/7/members/6': () => [200, { member: { role: 'member', status: 'active' }, cascaded: [] }],
      },
    })
    expect(wrapper.find(byTestId('community-name')).text()).toBe('Maple House')
    expect(wrapper.find(byTestId('tab-settings')).exists()).toBe(true)

    const rows = wrapper.findAll(byTestId('member'))
    expect(rows.map((r) => r.find('.v-list-item-title').text())).toEqual(['Boris (you)', 'Clara', 'Dmitry'])
    const indent = (i: number) => parseInt((rows[i]!.element as HTMLElement).style.paddingInlineStart)
    expect(indent(1)).toBeGreaterThan(indent(0))
    expect(indent(2)).toBeGreaterThan(indent(1))
    // Clara came by a known invite, Dmitry by an unknown one.
    const groups = wrapper.findAll(byTestId('invite-group'))
    expect(groups.map((g) => g.text())).toEqual(['Invite #A1B2C3D4E5'])
    expect(groups[0]!.element.nextElementSibling).toBe(rows[1]!.element)
    // The owner can act on the moderator and the member, never on themselves.
    expect(rows[0]!.find(byTestId('member-actions')).exists()).toBe(false)
    expect(rows[1]!.find(byTestId('member-actions')).exists()).toBe(true)

    const pendingCard = wrapper.find(byTestId('pending-members'))
    expect(pendingCard.text()).toContain('Fyodor')
    await pendingCard.find(byTestId('approve')).trigger('click')
    await flushPromises()
    expect(fake.calls.find((c) => c.method === 'PATCH')).toMatchObject({ path: '/api/v1/communities/7/members/6', body: { status: 'active' } })
  })

  it('lets the owner offer their role and withdraw the offer', async () => {
    let offer: Community['ownership_offer']
    const { wrapper, fake } = await mountAt('/communities/7', {
      routes: {
        'GET /api/v1/communities/7': () => [200, community({ ownership_offer: offer })],
        'GET /api/v1/communities/7/members': () => [200, { members }],
        'POST /api/v1/communities/7/ownership-offer': () => {
          offer = { user_id: 3, display_name: 'Clara', expires_at: '2027-01-03T00:00:00Z' }
          return [204]
        },
        'DELETE /api/v1/communities/7/ownership-offer': () => {
          offer = undefined
          return [204]
        },
      },
    })
    const inBody = (id: string) => document.body.querySelector<HTMLElement>(byTestId(id))
    await wrapper.findAll(byTestId('member'))[1]!.find(byTestId('member-actions')).trigger('click')
    await vi.waitFor(() => expect(inBody('action-offer-ownership')).not.toBeNull())
    inBody('action-offer-ownership')!.click()
    await vi.waitFor(() => expect(inBody('confirm-ownership')).not.toBeNull())
    expect(fake.calls.some((c) => c.method === 'POST')).toBe(false) // asks first
    inBody('confirm-ownership')!.click()
    await vi.waitFor(() => expect(wrapper.find(byTestId('ownership-offer')).text()).toContain('Clara'))
    expect(fake.calls.find((c) => c.method === 'POST')?.body).toEqual({ user_id: 3 })
    expect(wrapper.find(byTestId('ownership-accept')).exists()).toBe(false)
    await wrapper.find(byTestId('ownership-withdraw')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('ownership-offer')).exists()).toBe(false))
  })

  it('makes a member the owner only when they accept', async () => {
    let role: 'member' | 'owner' = 'member'
    const { wrapper } = await mountAt('/communities/7', {
      routes: {
        'GET /api/v1/communities/7': () => [
          200,
          community({
            membership: { role, status: 'active', joined_at: '' },
            ownership_offer: role === 'member' ? { user_id: 2, display_name: 'Boris', expires_at: '2027-01-03T00:00:00Z' } : undefined,
          }),
        ],
        'GET /api/v1/communities/7/members': () => [200, { members }],
        'POST /api/v1/communities/7/ownership-offer/accept': () => {
          role = 'owner'
          return [204]
        },
      },
    })
    expect(wrapper.find(byTestId('tab-settings')).exists()).toBe(false)
    expect(wrapper.find(byTestId('ownership-decline')).exists()).toBe(true)
    await wrapper.find(byTestId('ownership-accept')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('tab-settings')).exists()).toBe(true))
    expect(wrapper.find(byTestId('ownership-offer')).exists()).toBe(false)
  })

  it('tells a pending member to wait', async () => {
    const { wrapper } = await mountAt('/communities/7', {
      routes: { 'GET /api/v1/communities/7': () => [200, community({ membership: { role: 'member', status: 'pending', joined_at: '' } })] },
    })
    expect(wrapper.find(byTestId('pending-notice')).exists()).toBe(true)
    expect(wrapper.find(byTestId('member-tree')).exists()).toBe(false)
  })
})

describe('invite links', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  const preview = (extra: Partial<InvitePreview> = {}): InvitePreview => ({
    code: 'abcdefghijklmnop',
    community: { id: 7, title: 'Old Friends', description: '', member_count: 3, requires_approval: true },
    inviter_name: 'Emma',
    expires_at: '2027-01-01T00:00:00Z',
    membership: null,
    ...extra,
  })

  it('previews an invite before sign-in and sends the visitor to sign in', async () => {
    const { wrapper, router } = await mountAt('/join/abcdefghijklmnop', { routes: { 'GET /api/v1/invites/abcdefghijklmnop': () => [200, preview()] } }, null)
    expect(wrapper.find(byTestId('join-title')).text()).toBe('Old Friends')
    expect(wrapper.text()).toContain('Emma invites you to join')
    expect(wrapper.text()).toContain('A moderator approves new members')
    await wrapper.find(byTestId('join')).trigger('click')
    await waitForRoute(router, 'signin')
    expect(router.currentRoute.value.query.redirect).toBe('/join/abcdefghijklmnop')
  })

  it('joins and waits for approval', async () => {
    const { wrapper, fake } = await mountAt('/join/abcdefghijklmnop', {
      routes: {
        'GET /api/v1/invites/abcdefghijklmnop': () => [200, preview()],
        'POST /api/v1/invites/abcdefghijklmnop/accept': () => [200, { community_id: 7, membership: { role: 'member', status: 'pending', joined_at: '' } }],
      },
    })
    await wrapper.find(byTestId('join')).trigger('click')
    await flushPromises()
    expect(fake.calls.at(-1)).toMatchObject({ method: 'POST', auth: 'Bearer stored' })
    expect(wrapper.find(byTestId('join-pending')).exists()).toBe(true)
  })

  it('opens the community right away without approval', async () => {
    const { wrapper, router } = await mountAt('/join/abcdefghijklmnop', {
      routes: {
        'GET /api/v1/invites/abcdefghijklmnop': () => [200, preview({ community: { ...preview().community, requires_approval: false } })],
        'POST /api/v1/invites/abcdefghijklmnop/accept': () => [200, { community_id: 7, membership: { role: 'member', status: 'active', joined_at: '' } }],
        'GET /api/v1/communities/7': () => [200, community({ membership: { role: 'member', status: 'active', joined_at: '' } })],
        'GET /api/v1/communities/7/members': () => [200, { members }],
      },
    })
    await wrapper.find(byTestId('join')).trigger('click')
    await waitForRoute(router, 'community')
    expect(router.currentRoute.value.params.id).toBe('7')
  })

  it('explains a dead invite', async () => {
    const { wrapper } = await mountAt(
      '/join/abcdefghijklmnop',
      { routes: { 'GET /api/v1/invites/abcdefghijklmnop': () => [410, { error: { code: 'invite_unavailable', message: 'x' } }] } },
      null,
    )
    expect(wrapper.find(byTestId('join-problem')).text()).toContain('This invite can no longer be used')
  })
})
