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
import { fakeApi } from './test/fakeApi'

let wrapper: VueWrapper | undefined
const byTestId = (id: string) => `[data-testid="${id}"]`

async function mountAt(path: string, signedIn: boolean) {
  fakeApi({ currency: 'EUR' })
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
