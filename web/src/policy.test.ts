import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import en from '../../docs/privacy/en.md'
import ru from '../../docs/privacy/ru.md'
import App from './App.vue'
import { i18n } from './i18n'
import { vuetify } from './plugins/vuetify'
import { createAppRouter } from './router'
import { fakeApi, type Route } from './test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, signedIn: boolean, routes: Record<string, Route> = {}) {
  fakeApi({ currency: 'EUR', routes })
  if (signedIn) localStorage.setItem('gorage.session', 'stored')
  i18n.global.locale.value = 'en'
  const pinia = createPinia()
  setActivePinia(pinia)
  const router = createAppRouter(createMemoryHistory())
  wrapper = mount(App, { global: { plugins: [pinia, i18n, vuetify, router] }, attachTo: document.body })
  await router.push(path)
  await router.isReady()
  await flushPromises()
  return { wrapper, router }
}

describe('privacy policy', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('opens from sign-in without an account, in the chosen language', async () => {
    const { wrapper, router } = await mountAt('/signin', false)
    await wrapper.find(byTestId('privacy-link')).trigger('click')
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('privacy'))
    await vi.waitFor(() => expect(wrapper.find(`${byTestId('privacy')} h1`).text()).toBe('Privacy and trust'))
    i18n.global.locale.value = 'ru'
    await flushPromises()
    expect(wrapper.find(`${byTestId('privacy')} h1`).text()).toBe('Приватность и доверие')
  })

  it('is in the account menu', async () => {
    const { wrapper } = await mountAt('/', true)
    await wrapper.find(byTestId('user-menu')).trigger('click')
    await vi.waitFor(() => expect(document.querySelector(byTestId('menu-privacy'))?.getAttribute('href')).toBe('/privacy'))
  })

  it('has the same structure in every language', () => {
    const outline = (html: string) => {
      const doc = new DOMParser().parseFromString(html, 'text/html')
      return [...doc.querySelectorAll('h1, h2, p, ul, tr')].map((e) => (e.tagName === 'UL' ? `UL ${e.children.length}` : e.tagName))
    }
    expect(outline(ru)).toEqual(outline(en))
    expect(outline(en).filter((t) => t === 'H2').length).toBeGreaterThan(10)
  })
})

const me = (extra: object = {}) => ({
  id: 2, tg_id: 100002, tg_username: null, display_name: 'Boris', name_custom: true, avatar_url: null, avatar_consent: false, has_telegram_photo: false,
  preferred_currency: 'EUR', language: 'en', bot_started: false, is_admin: false, created_at: '2026-12-20T00:00:00Z', ...extra,
})
const closing = me({ delete_at: '2027-01-12T10:00:00Z' })

describe('who answers for the data', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it.each([
    ['anna@example.org', 'mailto:anna@example.org'],
    ['https://t.me/anna', 'https://t.me/anna'],
  ])('links to %s', async (contact, href) => {
    const { wrapper } = await mountAt('/privacy', false, { 'GET /api/v1/config': () => [200, { dev: false, admin_name: 'Anna', admin_contact: contact, chat_retention_days: 365, ban_retention_days: 90 }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId('admin-contact')).attributes('href')).toBe(href))
    const text = wrapper.find(byTestId('server-facts')).text()
    expect(text).toContain('Anna')
    expect(text).toContain('365 days')
    expect(text).toContain('90 days')
  })

  it('says so when nobody is named', async () => {
    const { wrapper } = await mountAt('/privacy', false)
    await vi.waitFor(() => expect(wrapper.find(byTestId('server-facts')).text()).toContain('has not given a contact'))
  })
})

describe('deleting the account', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => {
    wrapper?.unmount()
    document.body.innerHTML = ''
    vi.unstubAllGlobals()
  })

  it('explains a refusal, then deletes after the chosen days', async () => {
    const asked: unknown[] = []
    let refuse = 'owns_community'
    const { wrapper, router } = await mountAt('/settings', true, {
      'PUT /api/v1/me/deletion': ({ body }) => {
        asked.push(body)
        return refuse ? [409, { error: { code: refuse, message: 'x' } }] : [200, closing]
      },
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('delete-account')).exists()).toBe(true))
    await wrapper.find(byTestId('delete-account')).trigger('click')
    await flushPromises()
    const confirm = () => (document.querySelector(byTestId('delete-account-confirm')) as HTMLElement).click()
    confirm()
    await vi.waitFor(() => expect(document.querySelector(byTestId('delete-refusal'))?.textContent).toContain('You own a community'))
    refuse = 'open_deals'
    confirm()
    await vi.waitFor(() => expect(document.querySelector(byTestId('delete-refusal'))?.textContent).toContain('open reservations'))
    refuse = ''
    const thirty = document.querySelectorAll<HTMLInputElement>(`${byTestId('delete-days')} input`)[2]!
    thirty.click()
    await flushPromises()
    confirm()
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('closing'))
    expect(asked.at(-1)).toEqual({ days: 30 })
  })

  it('lets a member switch the mark off, without saying whether there is one', async () => {
    const sent: unknown[] = []
    const { wrapper } = await mountAt('/settings', true, { 'PATCH /api/v1/me': ({ body }) => (sent.push(body), [200, me({ mark_opt_out: true })]) })
    await vi.waitFor(() => expect(wrapper.find(byTestId('mark-switch')).exists()).toBe(true))
    expect(wrapper.find(byTestId('my-data')).text()).toContain('We do not show whether you have it')
    await wrapper.find(`${byTestId('mark-switch')} input`).setValue(false)
    await vi.waitFor(() => expect(sent).toEqual([{ mark_opt_out: true }]))
  })

  it('shows only the way back while the account waits', async () => {
    const { wrapper, router } = await mountAt('/conversations', true, { 'GET /api/v1/me': () => [200, closing], 'DELETE /api/v1/me/deletion': () => [200, me()] })
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('closing'))
    await vi.waitFor(() => expect(wrapper.find(byTestId('closing')).text()).toContain('Jan 12, 2027'))
    expect(wrapper.find(byTestId('user-menu')).exists()).toBe(false)
    await router.push('/privacy') // stays readable
    expect(router.currentRoute.value.name).toBe('privacy')
    await router.push('/')
    await vi.waitFor(() => expect(wrapper.find(byTestId('closing-restore')).exists()).toBe(true))
    await wrapper.find(byTestId('closing-restore')).trigger('click')
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('home'))
  })

  it.each([
    ['warns about unresolved reports', { delete_latest_at: '2027-02-11T10:00:00Z' }, 'closing-reported', 'not beyond Feb 11, 2027'],
    ['says that they put the deletion off', { delete_latest_at: '2027-02-11T10:00:00Z', delete_held_until: '2027-02-11T10:00:00Z' }, 'closing-held', 'by Feb 11, 2027'],
  ])('%s', async (_, extra, id, text) => {
    const { wrapper } = await mountAt('/', true, { 'GET /api/v1/me': () => [200, { ...closing, ...extra }] })
    await vi.waitFor(() => expect(wrapper.find(byTestId(id)).text()).toContain(text))
  })

  it('lets a banned person see why, ask for deletion and learn of a refusal', async () => {
    const asked: unknown[] = []
    let request: object | null = null
    const { wrapper, router } = await mountAt('/conversations', true, {
      'GET /api/v1/me': () => [200, me({ banned: { reason: 'asked for prepayment', since: '2026-12-20T00:00:00Z' } })],
      'GET /api/v1/me/deletion-request': () => [200, { request }],
      'PUT /api/v1/me/deletion-request': ({ body }) => {
        asked.push(body)
        request = { message: '', created_at: '2026-12-21T10:00:00Z', refused_at: null, refusal: '' }
        return [204]
      },
      'DELETE /api/v1/me/deletion-request': () => {
        request = { message: '', created_at: '2026-12-21T10:00:00Z', refused_at: '2026-12-22T10:00:00Z', refusal: 'a dispute is open' }
        return [204]
      },
    })
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('banned'))
    await vi.waitFor(() => expect(wrapper.find(byTestId('deletion-ask')).exists()).toBe(true))
    expect(wrapper.find(byTestId('ban-reason')).text()).toContain('asked for prepayment')
    expect(wrapper.find(byTestId('user-menu')).exists()).toBe(false)
    await wrapper.find(byTestId('deletion-ask')).trigger('click')
    await wrapper.find(`${byTestId('deletion-message')} textarea`).setValue(' please ')
    await wrapper.find('form').trigger('submit')
    await vi.waitFor(() => expect(wrapper.find(byTestId('deletion-waiting')).text()).toContain('Dec 21, 2026'))
    expect(asked).toEqual([{ message: 'please' }])
    await wrapper.find(byTestId('deletion-withdraw')).trigger('click') // here it brings the refusal
    await vi.waitFor(() => expect(wrapper.find(byTestId('deletion-refused')).text()).toContain('a dispute is open'))
    expect(wrapper.find(byTestId('deletion-ask')).exists()).toBe(true) // may ask again
  })

  it('lets the admin answer a request, a refusal only with a reason', async () => {
    const answers: unknown[] = []
    const waiting = { user_id: 5, display_name: 'Fyodor', message: 'please', created_at: '2026-12-21T10:00:00Z', banned_at: '2026-12-20T10:00:00Z', ban_reason: 'fraud', open_reports: 2 }
    const { wrapper } = await mountAt('/settings', true, {
      'GET /api/v1/me': () => [200, me({ is_admin: true })],
      'GET /api/v1/deletion-requests': () => [200, { requests: answers.length ? [] : [waiting] }],
      'PATCH /api/v1/deletion-requests/5': ({ body }) => (answers.push(body), [204]),
    })
    await vi.waitFor(() => expect(wrapper.find(byTestId('deletion-reports')).text()).toContain('2'))
    await wrapper.find(byTestId('deletion-refuse')).trigger('click')
    await flushPromises()
    const send = document.querySelector(byTestId('deletion-answer')) as HTMLButtonElement
    expect(send.disabled).toBe(true)
    const why = document.querySelector(`${byTestId('deletion-refusal')} textarea`) as HTMLTextAreaElement
    why.value = 'a dispute'
    why.dispatchEvent(new Event('input'))
    await flushPromises()
    send.click()
    await vi.waitFor(() => expect(answers).toEqual([{ approve: false, reason: 'a dispute' }]))
    await vi.waitFor(() => expect(wrapper.find(byTestId('deletion-requests')).exists()).toBe(false))
  })

  it('does not open the closing page of an ordinary account', async () => {
    const { router } = await mountAt('/closing', true)
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('home'))
  })
})
