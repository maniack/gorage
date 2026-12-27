import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { proofLink, startAppPath } from '../telegram/startapp'
import { fakeApi, type Route } from '../test/fakeApi'
import type { Kept } from './api'

const launch = vi.hoisted(() => ({ current: null as { initData: string; userId: number; startPath: string | null; startParam: string | null } | null }))
vi.mock('../telegram/miniapp', async (original) => ({ ...(await original<object>()), miniAppLaunch: () => launch.current }))

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, routes: Record<string, Route>, admin = false) {
  const fake = fakeApi({ currency: 'EUR', admin, routes: { 'GET /api/v1/config': () => [200, { dev: true, federation: true, telegram_bot_username: 'bob_bot' }], ...routes } })
  localStorage.setItem('gorage.session', 'stored')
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

const lead = 'lead_' + 'a'.repeat(43)
const back = 'back_' + 'b'.repeat(43)
const kept = (extra: Partial<Kept> = {}): Kept => ({ id: 3, community: 'Maple House', server: { name: 'Alice', url: 'https://alice.example' }, copied_at: '2026-12-27T10:00:00Z', role: 'owner', rescuer: false, allowed: false, can_lead: true, lead_param: lead, community_id: null, moved_to: null, recovery: '', recover_param: back, ...extra })
const community = (extra = {}): Route => () => [200, { id: 7, slug: 'm', title: 'Maple House', description: '', invite_policy: 'members', invite_quota: false, member_count: 4, created_at: '2026-01-01T00:00:00Z', membership: { role: 'owner', status: 'active', joined_at: '2026-01-01T00:00:00Z' }, ...extra }]

describe('kept communities', () => {
  beforeEach(() => {
    localStorage.clear()
    launch.current = null
  })
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('leads proving launches to the page', () => {
    expect(startAppPath(lead)).toBe('/kept')
    expect(startAppPath(back)).toBe('/kept')
    expect(startAppPath('lead_short')).toBeNull()
    expect(proofLink('bob_bot', lead)).toBe('https://t.me/bob_bot?startapp=' + lead)
  })

  it('switches only from a launch made for it', async () => {
    const { wrapper, fake } = await mountAt('/kept', { 'GET /api/v1/kept': () => [200, { kept: [kept()] }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('lead')).exists()).toBe(true))
    expect(wrapper.find(byTestId('lead')).attributes('href')).toBe(proofLink('bob_bot', lead))
    expect(wrapper.find(byTestId('lead-now')).exists()).toBe(false)
    expect(fake.calls.some((c) => c.path.endsWith('/lead'))).toBe(false)
    wrapper.unmount()

    launch.current = { initData: 'signed', userId: 100002, startPath: '/kept', startParam: lead }
    const again = await mountAt('/kept', { 'GET /api/v1/kept': () => [200, { kept: [kept()] }], 'POST /api/v1/kept/3/lead': () => [200, { community_id: 7 }], 'GET /api/v1/communities/7': community() })
    await vi.waitFor(() => expect(again.wrapper.find(byTestId('lead-now')).exists()).toBe(true))
    await again.wrapper.find(byTestId('lead-now')).trigger('click')
    await vi.waitFor(() => expect(again.router.currentRoute.value.name).toBe('community'))
    expect(again.fake.calls.find((c) => c.path.endsWith('/lead'))?.body).toEqual({ init_data: 'signed' })
  })

  it('shows a member only their own recovery, and a rescuer the requests', async () => {
    const mine = kept({ community_id: 7, can_lead: false, role: 'member' })
    const { wrapper } = await mountAt('/kept', { 'GET /api/v1/kept': () => [200, { kept: [mine] }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('recover')).exists()).toBe(true))
    expect(wrapper.find(byTestId('rescue-card')).exists()).toBe(false)
    wrapper.unmount()

    const { wrapper: w } = await mountAt('/kept', {
      'GET /api/v1/kept': () => [200, { kept: [{ ...mine, rescuer: true, recovery: 'requested' }] }],
      'GET /api/v1/kept/3/recoveries': () => [200, { recoveries: [{ display_name: 'Dave', tg_username: 'dave', status: 'requested', created_at: '2026-12-27T10:00:00Z' }] }],
      'POST /api/v1/kept/3/rescue-code': () => [201, { code: 'gorage-rescue1.x', expires_at: '2026-12-27T11:00:00Z' }],
    })
    await vi.waitFor(() => expect(w.find(byTestId('recovery')).text()).toContain('Dave'))
    expect(w.find(byTestId('recovery-waiting')).exists()).toBe(true)
    await w.find(byTestId('rescue-code')).trigger('click')
    await vi.waitFor(() => expect(w.find<HTMLInputElement>(`${byTestId('rescue-command')} input`).element.value).toBe('gorage rescue open --key rescue.key gorage-rescue1.x'))
  })

  it('tells where a moved community is and what to repeat', async () => {
    const { wrapper } = await mountAt('/communities/7', {
      'GET /api/v1/communities/7': community({ moved: true }),
      'GET /api/v1/communities/7/moved': () => [200, { server: { name: 'Bob', url: 'https://bob.example' }, uncopied: [{ kind: 'listing', id: 5, title: 'Oak table', count: 1 }, { kind: 'ownership', id: 7, title: 'Maple House', count: 1 }] }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('moved')).text()).toContain('Bob'))
    expect(wrapper.find(byTestId('uncopied')).text()).toContain('Oak table')
    expect(wrapper.findAll(byTestId('uncopied'))[1]!.text()).toContain('You became the owner')
    expect(wrapper.find(byTestId('tab-backups')).exists()).toBe(false)
  })

  it('asks the owner before giving the lead away', async () => {
    let decided: unknown
    const { wrapper } = await mountAt('/communities/7', {
      'GET /api/v1/communities/7': community(),
      'GET /api/v1/communities/7/lead-claim': () => [200, { server: { name: 'Bob', url: 'https://bob.example' }, by: 'Boris', by_owner: true, at: '2026-12-27T10:00:00Z', owner_outdated: true }],
      'POST /api/v1/communities/7/lead-claim': ({ body }) => {
        decided = body
        return [204]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('lead-claim')).exists()).toBe(true))
    expect(wrapper.find(byTestId('claim-owner-outdated')).exists()).toBe(true)
    await wrapper.find(byTestId('claim-refuse')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('lead-claim')).exists()).toBe(false))
    expect(decided).toEqual({ accept: false })
  })

  it('asks about reading my data until I answer, and lets me withdraw', async () => {
    const answers: unknown[] = []
    const backup = { id: 4, community: 'Maple House', status: 'connected', server: { name: 'Bob', url: 'https://bob.example', bot: 'bob_bot' }, last_seen_at: null, created_at: '2026-12-27T10:00:00Z', connected_at: null, copied_at: null, copy_problem: null, size: 0 }
    const { wrapper, router } = await mountAt('/communities/7', {
      'GET /api/v1/communities/7': community({ membership: { role: 'member', status: 'active', joined_at: '2026-01-01T00:00:00Z' } }),
      'GET /api/v1/communities/7/backups': () => [200, { backups: [backup] }],
      'PUT /api/v1/backups/4/consent': ({ body }) => {
        answers.push(body)
        return [204]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('consent')).text()).toContain('Bob'))
    await wrapper.find(byTestId('consent-allow')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('consent-bot')).attributes('href')).toBe('https://t.me/bob_bot?start=backup'))
    await wrapper.find(byTestId('consent-refuse')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('consent')).exists()).toBe(false))
    expect(answers).toEqual([{ allow: true }, { allow: false }])
    await router.push('/communities/7?tab=backups')
    await vi.waitFor(() => expect(wrapper.find(byTestId('consent-allow')).exists()).toBe(true))
  })

  it('shows what I allowed before anybody switches', async () => {
    const { wrapper } = await mountAt('/kept', {
      'GET /api/v1/kept': () => [200, { kept: [kept({ allowed: true, can_lead: false })] }],
      'GET /api/v1/kept/3/mine': () => [200, { listings: [{ title: 'Oak table', status: 'active', price_type: 'free', price_amount: null, currency: null }], deals: [{ title: 'Lamp', role: 'buyer', status: 'reserved', agreed_price: null, currency: null, created_at: '2026-12-27T10:00:00Z', counterpart: null }] }],
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('kept-mine')).text()).toContain('Oak table'))
    expect(wrapper.find(byTestId('kept-mine')).text()).toContain('Member')
  })

  it('shows where a server is now, and lets the admin block one', async () => {
    const bob = { name: 'Bob', url: 'https://new.example', former: ['https://old.example'], last_seen_at: '2026-12-27T10:00:00Z' }
    const { wrapper } = await mountAt('/servers', { 'GET /api/v1/servers': () => [200, { servers: [bob] }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('known-server')).text()).toContain('https://old.example'))
    expect(wrapper.find(byTestId('server-block')).exists()).toBe(false)
    expect(wrapper.find(byTestId('introduce')).exists()).toBe(false)
    wrapper.unmount()

    let blocked = false
    const { wrapper: w, fake } = await mountAt(
      '/servers',
      {
        'GET /api/v1/servers': () => [200, { servers: [{ ...bob, key: 'ab', blocked }] }],
        'PUT /api/v1/servers/ab/block': () => {
          blocked = true
          return [204]
        },
        'GET /api/v1/server/backups': () => [200, { reply_code: '', kept: [], requested: [], introduce: null }],
        'PUT /api/v1/server/introduce': () => [204],
      },
      true,
    )
    await vi.waitFor(() => expect(w.find(byTestId('introduce')).exists()).toBe(true))
    await w.find(`${byTestId('introduce')} input`).setValue(true)
    await vi.waitFor(() => expect(fake.calls.find((c) => c.path.endsWith('/introduce'))?.body).toEqual({ introduce: true }))
    await w.find(byTestId('server-block')).trigger('click')
    await vi.waitFor(() => expect(w.find(byTestId('server-block')).text()).toBe('Unblock'))
  })
})
