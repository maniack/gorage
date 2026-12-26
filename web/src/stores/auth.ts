import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { ApiError, createApiClient } from '../api/client'
import type { DevUser, Me, MePatch, Session } from '../api/types'
import { miniAppLaunch } from '../telegram/miniapp'
import { useUiStore } from './ui'

const TOKEN_KEY = 'gorage.session'

function readToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_KEY)
  } catch {
    return null
  }
}

function writeToken(token: string | null) {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    // storage unavailable: the session lives until the page is closed
  }
}

// The bearer token is kept in localStorage rather than a cookie because
// Telegram WebViews handle cookies inconsistently (DESIGN §5).
export const useAuthStore = defineStore('auth', () => {
  const token = ref<string | null>(readToken())
  const me = ref<Me | null>(null)
  const banned = ref(false)
  const api = createApiClient(() => token.value, { onUnauthorized: () => clear() })
  let loading: Promise<void> | null = null

  const signedIn = computed(() => me.value !== null)
  const needsOnboarding = computed(() => me.value !== null && me.value.preferred_currency === null)

  // The UI language follows the account once it is known.
  const ui = useUiStore()
  watch(
    () => me.value?.language,
    (lang) => {
      if (lang) ui.setLocale(lang)
    },
  )

  function clear() {
    token.value = null
    me.value = null
    loading = null
    writeToken(null)
  }

  function setSession(s: Session) {
    token.value = s.token
    writeToken(s.token)
    me.value = s.user
    banned.value = false
    loading = Promise.resolve()
  }

  async function loadMe() {
    if (!token.value) return
    try {
      me.value = await api.get<Me>('/me')
    } catch (e) {
      if (e instanceof ApiError && e.code === 'banned') {
        banned.value = true
        clear()
        return
      }
      if (e instanceof ApiError && e.status === 401) return // already cleared
      throw e
    }
  }

  // In a Mini App the Telegram account is authoritative: a stored session of
  // another account (or none) is replaced by one from initData.
  async function loadSession() {
    await loadMe()
    const tma = miniAppLaunch()
    if (!tma?.initData || (me.value && me.value.tg_id === tma.userId)) return
    try {
      await signInWebApp(tma.initData)
    } catch (e) {
      if (!(e instanceof ApiError)) throw e
      // banned or rejected: the sign-in page explains
    }
  }

  // ensureLoaded resolves the session once per page load; route guards await it.
  function ensureLoaded(): Promise<void> {
    loading ??= loadSession().catch((e: unknown) => {
      loading = null // allow a retry after a network error
      throw e
    })
    return loading
  }

  async function handleSignIn(p: Promise<Session>) {
    try {
      setSession(await p)
    } catch (e) {
      if (e instanceof ApiError && e.code === 'banned') banned.value = true
      throw e
    }
  }

  const devUsers = () => api.get<{ users: DevUser[] }>('/dev/users').then((r) => r.users)
  const signInDev = (tgId: number) => handleSignIn(api.post<Session>('/auth/dev', { tg_id: tgId }))
  // The widget's fields are posted as is: the signature covers them all.
  const signInWidget = (fields: Record<string, string>) => handleSignIn(api.post<Session>('/auth/telegram/widget', fields))
  const signInWebApp = (initData: string) => handleSignIn(api.post<Session>('/auth/telegram/webapp', { init_data: initData }))

  // refreshMe picks up server-side changes, e.g. bot_started after /start.
  async function refreshMe() {
    if (token.value) await loadMe()
  }

  async function signOut() {
    try {
      await api.delete('/auth/session')
    } finally {
      clear()
    }
  }

  async function updateMe(patch: MePatch) {
    me.value = await api.patch<Me>('/me', patch)
  }

  return {
    api,
    me,
    banned,
    signedIn,
    needsOnboarding,
    ensureLoaded,
    refreshMe,
    devUsers,
    signInDev,
    signInWidget,
    signInWebApp,
    signOut,
    updateMe,
    token,
  }
})
