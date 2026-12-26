import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import { i18n, saveLocale, type Locale } from '../i18n'
import { vuetify } from '../plugins/vuetify'
import { watchTelegramTheme } from '../telegram/miniapp'

export const THEMES = ['system', 'light', 'dark'] as const
export type Theme = (typeof THEMES)[number]

const THEME_KEY = 'gorage.theme'

function loadTheme(): Theme {
  try {
    const v = localStorage.getItem(THEME_KEY)
    return (THEMES as readonly string[]).includes(v ?? '') ? (v as Theme) : 'system'
  } catch {
    return 'system'
  }
}

// Device-level UI preferences; account settings (language, currency) are
// synced with /me by the auth store.
export const useUiStore = defineStore('ui', () => {
  const locale = i18n.global.locale
  const theme = ref<Theme>(loadTheme())

  // In a Mini App "system" means Telegram's theme rather than the OS one.
  const telegramDark = ref<boolean | null>(watchTelegramTheme((dark) => (telegramDark.value = dark)))
  const effective = () =>
    theme.value === 'system' && telegramDark.value !== null ? (telegramDark.value ? 'dark' : 'light') : theme.value

  void vuetify.theme.change(effective())
  watch(telegramDark, () => void vuetify.theme.change(effective()))
  watch(theme, (t) => {
    void vuetify.theme.change(effective())
    try {
      localStorage.setItem(THEME_KEY, t)
    } catch {
      // not persisted; the choice still applies for this session
    }
  })

  // A single app-wide snackbar for short confirmations ("Link copied").
  const toast = ref<{ text: string; color?: string; action?: { label: string; to: string } } | null>(null)
  function notify(text: string, color?: string, action?: { label: string; to: string }) {
    toast.value = { text, color, action }
  }

  // Dev mode is detected once from the server (dev routes exist only with --dev).
  const devMode = ref(false)

  function setLocale(l: Locale) {
    locale.value = l
    document.documentElement.lang = l
    saveLocale(l)
  }

  return { theme, locale, setLocale, toast, notify, devMode }
})
