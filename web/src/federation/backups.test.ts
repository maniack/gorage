import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from '../App.vue'
import { i18n } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { createAppRouter } from '../router'
import { fakeApi, type FakeApiOptions, type Route } from '../test/fakeApi'
import type { Backup } from './api'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, api: FakeApiOptions) {
  const fake = fakeApi({ currency: 'EUR', ...api })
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
  return { wrapper, fake }
}

const config: Route = () => [200, { dev: true, federation: true }]
const community = (role: string): Route => () => [
  200,
  { id: 7, slug: 'maple-house', title: 'Maple House', description: '', invite_policy: 'members', invite_quota: false, member_count: 4, created_at: '2026-01-01T00:00:00Z', membership: { role, status: 'active', joined_at: '2026-01-01T00:00:00Z' } },
]
const backup = (extra: Partial<Backup> = {}): Backup => ({ id: 3, community: 'Maple House', status: 'connected', server: { name: "Bob's server", url: 'https://bob.example' }, last_seen_at: '2026-12-27T10:00:00Z', created_at: '2026-12-27T09:00:00Z', connected_at: '2026-12-27T09:30:00Z', copied_at: null, copy_problem: null, size: 0, ...extra })

describe('backup servers', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('is absent when the server does not take part', async () => {
    const { wrapper } = await mountAt('/communities/7?tab=backups', { admin: true, routes: { 'GET /api/v1/communities/7': community('owner') } })
    await vi.waitFor(() => expect(wrapper.find(byTestId('community-name')).exists()).toBe(true))
    expect(wrapper.find(byTestId('tab-backups')).exists()).toBe(false)
  })

  it('shows members where the data is kept, without controls', async () => {
    const { wrapper } = await mountAt('/communities/7?tab=backups', {
      routes: { 'GET /api/v1/config': config, 'GET /api/v1/communities/7': community('member'), 'GET /api/v1/communities/7/backups': () => [200, { backups: [backup({ copy_problem: 'no_keys' })] }], 'GET /api/v1/communities/7/rescuers': () => [200, { rescuers: [{ user_id: 1, display_name: 'Anna', role: 'owner', key_added_at: null }], server_code: 'AAAA' }] },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup')).exists()).toBe(true))
    expect(wrapper.find(byTestId('backup')).text()).toContain("Bob's server")
    expect(wrapper.find(byTestId('copy-problem')).text()).toContain('adds a key')
    await vi.waitFor(() => expect(wrapper.find(byTestId('rescuer')).text()).toContain('Anna'))
    expect(wrapper.find(byTestId('rescue-key-form')).exists()).toBe(false)
    expect(wrapper.find(byTestId('rescuer-dismiss')).exists()).toBe(false)
    expect(wrapper.find(byTestId('backup-disconnect')).exists()).toBe(false)
    expect(wrapper.find(byTestId('backup-request')).exists()).toBe(false)
  })

  it('leads the owner through the codes', async () => {
    let state: Backup[] = []
    const { wrapper, fake } = await mountAt('/communities/7?tab=backups', {
      routes: {
        'GET /api/v1/config': config,
        'GET /api/v1/communities/7': community('owner'),
        'GET /api/v1/communities/7/backups': () => [200, { backups: state }],
        'POST /api/v1/communities/7/backups': () => {
          state = [backup({ status: 'approved', server: null })]
          return [201, state[0]]
        },
        'POST /api/v1/backups/3/code': () => [201, { code: 'gorage1.abc', expires_at: '2026-12-27T11:00:00Z' }],
        'POST /api/v1/backups/3/confirm': ({ body }) => {
          if ((body as { reply_code: string }).reply_code !== 'GOOD') return [422, { error: { code: 'validation_failed', message: '' } }]
          state = [backup()]
          return [200, state[0]]
        },
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup-request')).exists()).toBe(true))
    await wrapper.find(byTestId('backup-request')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup-make-code')).exists()).toBe(true))
    await wrapper.find(byTestId('backup-make-code')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find<HTMLInputElement>(`${byTestId('backup-code')} input`).element.value).toBe('gorage1.abc'))

    const reply = async (v: string) => {
      await wrapper.find(`${byTestId('backup-reply')} input`).setValue(v)
      await wrapper.find('form').trigger('submit')
      await flushPromises()
    }
    await reply('BAD')
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup-pending')).text()).toContain('does not match'))
    await reply('GOOD')
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup')).exists()).toBe(true))
    expect(wrapper.find(byTestId('backup-pending')).exists()).toBe(false)
    expect(fake.calls.filter((c) => c.path.endsWith('/confirm'))).toHaveLength(2)
  })

  it('takes a public rescue key and warns about a secret one', async () => {
    let added: string | null = null
    const { wrapper } = await mountAt('/communities/7?tab=backups', {
      routes: {
        'GET /api/v1/config': config,
        'GET /api/v1/communities/7': community('owner'),
        'GET /api/v1/communities/7/members': () => [200, { members: [] }],
        'GET /api/v1/communities/7/backups': () => [200, { backups: [backup()] }],
        'GET /api/v1/communities/7/rescuers': () => [200, { rescuers: [{ user_id: 2, display_name: 'Boris', role: 'owner', key_added_at: added }], server_code: 'AAAA' }],
        'PUT /api/v1/communities/7/rescue-key': ({ body }) => {
          if (!(body as { public_key: string }).public_key.startsWith('age1')) return [422, { error: { code: 'validation_failed', message: '' } }]
          added = '2026-12-27T10:00:00Z'
          return [204]
        },
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('rescue-key-form')).exists()).toBe(true))
    const give = async (v: string) => {
      await wrapper.find(`${byTestId('rescue-key')} textarea`).setValue(v)
      await wrapper.find(byTestId('rescue-key-form')).trigger('submit')
      await flushPromises()
    }
    await give('AGE-SECRET-KEY-PQ-1ABC')
    expect(wrapper.find(byTestId('rescue-key-form')).text()).toContain('secret key!')
    await give('age1pq1abc')
    await vi.waitFor(() => expect(wrapper.find(byTestId('rescue-key-form')).exists()).toBe(false))
    expect(wrapper.find(byTestId('rescuer')).text()).toContain('key added')
  })

  it('shows the admin what a code is about before agreeing', async () => {
    const accepted: boolean[] = []
    const { wrapper } = await mountAt('/settings', {
      admin: true,
      routes: {
        'GET /api/v1/config': config,
        'GET /api/v1/server/backups': () => [200, { reply_code: 'AAAA-BBBB', kept: [], requested: [backup({ id: 9, status: 'requested', server: null })] }],
        'POST /api/v1/server/backups': ({ body }) => {
          const { code, accept } = body as { code: string; accept: boolean }
          if (code !== 'gorage1.abc') return [422, { error: { code: 'validation_failed', message: '' } }]
          accepted.push(accept)
          return [200, { community: 'Book Club', members: 12, server: { name: 'Alice', url: 'https://alice.example' }, reply_code: accept ? 'AAAA-BBBB' : '' }]
        },
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('backup-requested')).exists()).toBe(true))
    const look = async (v: string) => {
      await wrapper.find(`${byTestId('offer-code')} input`).setValue(v)
      await wrapper.find(`${byTestId('server-backups')} form`).trigger('submit')
      await flushPromises()
    }
    await look('nonsense')
    expect(wrapper.find(byTestId('server-backups')).text()).toContain('expired')
    await look('gorage1.abc')
    expect(wrapper.find(byTestId('offer')).text()).toContain('Book Club')
    expect(accepted).toEqual([false])
    await wrapper.find(byTestId('offer-accept')).trigger('click')
    await vi.waitFor(() => expect(wrapper.find<HTMLInputElement>(`${byTestId('offer-reply')} input`).element.value).toBe('AAAA-BBBB'))
    expect(accepted).toEqual([false, true])
  })
})
