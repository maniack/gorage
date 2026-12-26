import { createI18n } from 'vue-i18n'
import { en as vuetifyEn, ru as vuetifyRu } from 'vuetify/locale'
import en from './locales/en.json'
import ru from './locales/ru.json'

export const LOCALES = ['ru', 'en'] as const
export type Locale = (typeof LOCALES)[number]

const STORAGE_KEY = 'gorage.locale'

function isLocale(v: unknown): v is Locale {
  return typeof v === 'string' && (LOCALES as readonly string[]).includes(v)
}

function fromTag(tag: string | undefined | null): Locale | null {
  const base = tag?.toLowerCase().split('-')[0]
  return isLocale(base) ? base : null
}

interface TelegramWindow {
  Telegram?: { WebApp?: { initDataUnsafe?: { user?: { language_code?: string } } } }
}

// detectLocale: explicit choice > Telegram user language > browser languages > en.
export function detectLocale(win: Window & TelegramWindow = window): Locale {
  const saved = safeStorage(win)?.getItem(STORAGE_KEY)
  if (isLocale(saved)) return saved
  const tg = fromTag(win.Telegram?.WebApp?.initDataUnsafe?.user?.language_code)
  if (tg) return tg
  for (const tag of win.navigator.languages ?? [win.navigator.language]) {
    const l = fromTag(tag)
    if (l) return l
  }
  return 'en'
}

export function saveLocale(locale: Locale, win: Window = window): void {
  safeStorage(win)?.setItem(STORAGE_KEY, locale)
}

// Storage can throw in private modes and some WebViews.
function safeStorage(win: Window): Storage | null {
  try {
    return win.localStorage
  } catch {
    return null
  }
}

// Russian has three plural forms (1 участник, 3 участника, 5 участников);
// messages give four choices: zero | one | few | many.
function russianPlural(choice: number, choicesLength: number): number {
  if (choice === 0) return 0
  const tens = choice % 100
  const units = choice % 10
  const form = tens >= 11 && tens <= 14 ? 3 : units === 1 ? 1 : units >= 2 && units <= 4 ? 2 : 3
  return Math.min(form, choicesLength - 1)
}

export function createAppI18n(locale: Locale = detectLocale()) {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    pluralRules: { ru: russianPlural },
    // Vuetify's own strings (aria labels, "No data", …) live under $vuetify.
    messages: { en: { ...en, $vuetify: vuetifyEn }, ru: { ...ru, $vuetify: vuetifyRu } },
  })
}

// The app-wide instance. Stores use it directly because they may be created
// outside component setup (e.g. by a route guard), where useI18n() is unavailable.
export const i18n = createAppI18n()
