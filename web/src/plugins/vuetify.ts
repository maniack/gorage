import { useI18n } from 'vue-i18n'
import { createVuetify } from 'vuetify'
import { aliases, mdi } from 'vuetify/iconsets/mdi-svg'
import { createVueI18nAdapter } from 'vuetify/locale/adapters/vue-i18n'
import 'vuetify/styles'
import { i18n } from '../i18n'

// Dark enough for white text and for orange text on white (4.5:1, see the test);
// the logo's own orange gives only 3:1.
const brand = '#a84f12'

// The adapter is typed for an untyped I18n; ours carries the message schema.
type AdapterI18n = Parameters<typeof createVueI18nAdapter>[0]['i18n']

export function createAppVuetify() {
  return createVuetify({
    theme: {
      defaultTheme: 'system',
      themes: {
        light: { colors: { primary: brand, 'on-primary': '#ffffff', secondary: '#4a5568' } },
        dark: { colors: { primary: '#f0954f', 'on-primary': '#1f1307', secondary: '#a0aec0' } },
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
