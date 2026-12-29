import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import App from './App.vue'
import type { Community } from './api/types'
import { i18n } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import { fakeApi, type Route } from './test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

const community: Community = {
  id: 7,
  slug: 'maple-house',
  title: 'Maple House',
  description: '',
  invite_policy: 'members',
  invite_quota: false,
  member_count: 4,
  created_at: '2026-01-01T00:00:00Z',
  membership: { role: 'owner', status: 'active', joined_at: '2026-01-01T00:00:00Z' },
}

// Every screen must get out of a failed load: say so, and try again on request.
describe('a screen that cannot load its data', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it.each([
    ['/communities', 'GET /api/v1/communities'],
    ['/communities/7', 'GET /api/v1/communities/7'],
    ['/communities/7?tab=members', 'GET /api/v1/communities/7/members'],
    ['/communities/7?tab=invites', 'GET /api/v1/communities/7/invites'],
    ['/communities/7?tab=journal', 'GET /api/v1/communities/7/journal'],
    ['/listings/5', 'GET /api/v1/listings/5'],
    ['/listings/5/edit', 'GET /api/v1/listings/5'],
    ['/conversations/3', 'GET /api/v1/conversations/3'],
    ['/deals/4', 'GET /api/v1/deals/4'],
    ['/users/2', 'GET /api/v1/users/2'],
    ['/join/abc', 'GET /api/v1/invites/abc'],
    ['/servers', 'GET /api/v1/servers'],
    ['/kept', 'GET /api/v1/kept'],
  ])('%s', async (path, request) => {
    let tries = 0
    const failing: Record<string, Route> = {
      'GET /api/v1/communities/7': () => [200, community],
      'GET /api/v1/communities': () => [200, { communities: [community] }],
      [request]: () => {
        tries++
        return [500, { error: { code: 'internal', message: 'x' } }]
      },
    }
    fakeApi({ currency: 'EUR', routes: failing })
    localStorage.setItem('gorage.session', 'stored')
    window.innerWidth = 1280
    vuetify.display.update()
    i18n.global.locale.value = 'en'
    const pinia = createPinia()
    setActivePinia(pinia)
    const router = createAppRouter(createMemoryHistory())
    const w = (wrapper = mount(App, { global: { plugins: [pinia, i18n, vuetify, router] }, attachTo: document.body }))
    await router.push(path)
    await vi.waitFor(() => expect(w.findAll(byTestId('load-failed'))).toHaveLength(1))
    expect(router.currentRoute.value.fullPath).toBe(path)
    expect(w.find('.v-main form').exists()).toBe(false) // nothing to save over what was not loaded

    const before = tries
    await w.find(byTestId('load-retry')).trigger('click')
    await flushPromises()
    expect(tries).toBe(before + 1)
  })
})
