<script setup lang="ts">
import { mdiBellOutline, mdiCogOutline, mdiLogout, mdiMagnify, mdiPlus, mdiShieldAccountOutline } from '@mdi/js'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useDisplay } from 'vuetify'
import RatesCredit from './components/RatesCredit.vue'
import UserAvatar from './components/UserAvatar.vue'
import BotBanner from './telegram/BotBanner.vue'
import { NAV_ITEMS } from './navigation'
import { htmlToText } from './live/text'
import { useAuthStore } from './stores/auth'
import { useConfigStore } from './stores/config'
import { useInboxStore } from './stores/inbox'
import { RECONNECTED, useLiveStore } from './stores/live'
import { useRatesStore } from './stores/rates'
import { useUiStore } from './stores/ui'

// The ui store applies the saved theme before any view renders.
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { mdAndUp, lgAndUp } = useDisplay()

// Where the floating button would cover the page's own controls: the editor
// itself, the chat's send button, and the QR code of a deal.
const FAB_HIDDEN = ['listing-new', 'listing-edit', 'conversation', 'deal']

// Sign-in and first-run screens get only the brand bar.
const chrome = computed(() => auth.signedIn && !auth.confined && !route.meta.bare)

const query = ref('')
watch(
  () => route.query.q,
  (q) => (query.value = typeof q === 'string' ? q : ''),
  { immediate: true },
)
const searchOpen = ref(false)
function search() {
  const q = query.value?.trim() // null once cleared
  // In the feed the filters stay: the search is one of them.
  const { q: _, ...filters } = route.name === 'home' ? route.query : {}
  void router.push({ name: 'home', query: q ? { ...filters, q } : filters })
  searchOpen.value = false
}

function clearSearch() {
  query.value = ''
  if (route.query.q) search()
}

const handle = computed(() => (auth.me?.tg_username ? '@' + auth.me.tg_username : ''))
const ui = useUiStore()
// Live events: one connection while signed in; notifications become toasts,
// and new messages refresh the unread badge.
const live = useLiveStore()
const inbox = useInboxStore()
watch(
  () => (auth.signedIn && !auth.confined ? auth.token : null),
  (token) => {
    if (token) {
      live.start(token)
      void inbox.refresh()
    } else {
      live.stop()
      inbox.clear()
    }
  },
  { immediate: true },
)
live.on('message', () => void inbox.refresh())
live.on(RECONNECTED, () => void inbox.refresh())
live.on('notification', (data) => {
  const n = data as { text?: string; button_text?: string; path?: string }
  // No toast for the chat (or page) the user is already looking at.
  if (!n.text || (n.path && route.fullPath === n.path)) return
  ui.notify(htmlToText(n.text), undefined, n.path && n.button_text ? { label: n.button_text, to: n.path } : undefined)
})
// Rates follow the preferred currency; navigation keeps them fresh.
const rates = useRatesStore()
watch(() => route.fullPath, rates.refresh)
const cfg = useConfigStore()
// A build between releases is named by its commit: seven digits are enough.
const version = computed(() => cfg.config?.version?.replace(/^([0-9a-f]{7})[0-9a-f]{33}$/, '$1') ?? '')
const thisYear = new Date().getFullYear()
const years = thisYear > 2026 ? `2026–${thisYear}` : '2026'
onMounted(async () => {
  try {
    ui.devMode = (await cfg.load()).dev
  } catch {
    ui.devMode = false
  }
})

const toastOpen = computed({
  get: () => ui.toast !== null,
  set: (v) => {
    if (!v) ui.toast = null
  },
})

async function signOut() {
  await auth.signOut().catch(() => undefined) // signed out locally either way
  await router.replace({ name: 'signin' })
}
</script>

<template>
  <v-app>
    <v-app-bar flat border density="comfortable">
      <template #prepend>
        <RouterLink to="/" class="brand" data-testid="brand">
          <img src="/logo.png" alt="" width="36" height="36" />
          <span v-if="mdAndUp || !chrome">{{ t('app.title') }}</span>
        </RouterLink>
      </template>

      <template v-if="chrome">
        <nav v-if="mdAndUp" class="d-flex ml-4" data-testid="top-nav">
          <!-- Labels from lg up; icons with tooltips on medium widths keep room for search. -->
          <v-tooltip v-for="item in NAV_ITEMS" :key="item.name" :text="t(item.label)" :disabled="lgAndUp" location="bottom">
            <template #activator="{ props: tip }">
              <v-btn
                v-bind="tip"
                :class="{ 'px-3': lgAndUp }"
                :to="{ name: item.name }"
                :exact="item.name === 'home'"
                variant="text"
                active-color="primary"
                :prepend-icon="lgAndUp ? item.icon : undefined"
                :icon="lgAndUp ? undefined : true"
                :aria-label="t(item.label)"
              >
                <template v-if="lgAndUp">{{ t(item.label) }}</template>
                <v-badge v-if="lgAndUp && item.name === 'conversations' && inbox.unread" :content="inbox.unread" color="primary" inline data-testid="nav-unread" />
                <v-badge v-if="!lgAndUp" :model-value="item.name === 'conversations' && inbox.unread > 0" :content="inbox.unread" color="primary" data-testid="nav-unread"><v-icon :icon="item.icon" /></v-badge>
              </v-btn>
            </template>
          </v-tooltip>
        </nav>
        <v-spacer v-if="!mdAndUp" />
        <v-text-field
          v-if="mdAndUp"
          v-model="query"
          class="app-search ml-auto mr-4 pl-4"
          :placeholder="t('search.placeholder')"
          :prepend-inner-icon="mdiMagnify"
          variant="solo-filled"
          density="compact"
          flat
          rounded="lg"
          hide-details
          single-line
          clearable
          data-testid="search"
          @keydown.enter="search"
          @click:clear="clearSearch"
        />
        <v-btn v-else icon :aria-label="t('search.open')" data-testid="search-toggle" @click="searchOpen = !searchOpen">
          <v-icon :icon="mdiMagnify" />
        </v-btn>

        <v-btn v-if="mdAndUp" color="primary" variant="flat" class="mr-2" :prepend-icon="mdiPlus" :to="{ name: 'listing-new' }" data-testid="post-listing">
          {{ t('listings.post') }}
        </v-btn>
        <v-menu location="bottom end">
          <template #activator="{ props }">
            <v-btn icon v-bind="props" class="mr-2" rounded="circle" :aria-label="t('menu.account')" data-testid="user-menu">
              <UserAvatar :name="auth.me?.display_name ?? ''" :url="auth.me?.avatar_url" size="36" variant="flat" />
            </v-btn>
          </template>
          <v-list min-width="240" density="comfortable">
            <v-list-item :title="auth.me?.display_name" :subtitle="handle" />
            <v-divider class="my-1" />
            <v-list-item :to="{ name: 'settings' }" :prepend-icon="mdiCogOutline" :title="t('nav.settings')" data-testid="menu-settings" />
            <v-list-item :to="{ name: 'privacy' }" :prepend-icon="mdiShieldAccountOutline" :title="t('nav.privacy')" data-testid="menu-privacy" />
            <v-list-item v-if="ui.devMode" :to="{ name: 'dev-notifications' }" :prepend-icon="mdiBellOutline" :title="t('dev.notifications')" data-testid="menu-dev-notifications" />
            <v-list-item :prepend-icon="mdiLogout" :title="t('menu.signOut')" data-testid="menu-signout" @click="signOut" />
          </v-list>
        </v-menu>
      </template>

      <template v-if="chrome && !mdAndUp && searchOpen" #extension>
        <v-text-field
          v-model="query"
          class="mx-3"
          :placeholder="t('search.placeholder')"
          :prepend-inner-icon="mdiMagnify"
          variant="solo-filled"
          density="compact"
          flat
          hide-details
          single-line
          clearable
          autofocus
          data-testid="search"
          @keydown.enter="search"
          @click:clear="clearSearch"
        />
      </template>
    </v-app-bar>

    <v-main>
      <v-container class="py-6" :class="{ 'above-fab': chrome && !mdAndUp }" max-width="960">
        <BotBanner v-if="chrome" />
        <RouterView />
        <!-- On phones, which have no footer. -->
        <div v-if="!mdAndUp" class="text-body-small text-center mt-8"><RatesCredit v-if="chrome" /></div>
      </v-container>
      <!-- Phones have the bottom bar there. -->
      <footer v-if="mdAndUp" class="about border-t text-body-small text-medium-emphasis" data-testid="about">
        <span>{{ t('app.title') }} © {{ years }} maniack</span>
        <router-link :to="{ name: 'privacy' }" class="text-medium-emphasis">{{ t('nav.privacy') }}</router-link>
        <RatesCredit v-if="chrome" />
        <span v-if="version" :title="cfg.config?.version" data-testid="version">{{ version }}</span>
      </footer>
    </v-main>

    <v-snackbar v-model="toastOpen" :timeout="ui.toast?.action ? 6000 : 2000" :color="ui.toast?.color" data-testid="toast">
      {{ ui.toast?.text }}
      <template v-if="ui.toast?.action" #actions>
        <v-btn color="primary" variant="text" :to="ui.toast.action.to" data-testid="toast-action" @click="toastOpen = false">{{ ui.toast.action.label }}</v-btn>
      </template>
    </v-snackbar>

    <v-fab
      v-if="chrome && !mdAndUp && !FAB_HIDDEN.includes(String(route.name))"
      :icon="mdiPlus"
      color="primary"
      app
      location="bottom end"
      class="mb-16"
      :to="{ name: 'listing-new' }"
      :aria-label="t('listings.post')"
      data-testid="post-listing-fab"
    />

    <v-bottom-navigation v-if="chrome && !mdAndUp && NAV_ITEMS.length > 1" grow data-testid="bottom-nav">
      <v-btn v-for="item in NAV_ITEMS" :key="item.name" :to="{ name: item.name }" :exact="item.name === 'home'" active-color="primary">
        <v-badge :model-value="item.name === 'conversations' && inbox.unread > 0" :content="inbox.unread" color="primary" data-testid="nav-unread">
          <v-icon :icon="item.icon" />
        </v-badge>
        <span>{{ t(item.label) }}</span>
      </v-btn>
    </v-bottom-navigation>
  </v-app>
</template>
