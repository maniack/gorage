import { useI18n } from 'vue-i18n'
import { createVuetify } from 'vuetify'
import { aliases, mdi } from 'vuetify/iconsets/mdi-svg'
import { createVueI18nAdapter } from 'vuetify/locale/adapters/vue-i18n'
import 'vuetify/styles'
import { i18n } from '../i18n'

const brand = '#e07a2f'

// The adapter is typed for an untyped I18n; ours carries the message schema.
type AdapterI18n = Parameters<typeof createVueI18nAdapter>[0]['i18n']

export function createAppVuetify() {
  return createVuetify({
    theme: {
      defaultTheme: 'system',
      themes: {
        light: { colors: { primary: brand, secondary: '#4a5568' } },
        dark: { colors: { primary: '#f0954f', secondary: '#a0aec0' } },
      },
    },
    // SVG icons from @mdi/js are tree-shaken into the bundle: no icon font, no CDN.
    icons: { defaultSet: 'mdi', aliases, sets: { mdi } },
    locale: { adapter: createVueI18nAdapter({ i18n: i18n as unknown as AdapterI18n, useI18n }) },
    defaults: {
      VCard: { rounded: 'lg', variant: 'flat', border: true },
      VTextField: { variant: 'outlined', density: 'comfortable' },
      VAutocomplete: { variant: 'outlined', density: 'comfortable' },
    },
  })
}

// The app-wide instance; the ui store switches its theme from outside components.
export const vuetify = createAppVuetify()
