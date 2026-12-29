<script setup lang="ts">
import { mdiSend } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useDisplay } from 'vuetify'
import { ApiError } from '../api/client'
import type { DevUser } from '../api/types'
import UserAvatar from '../components/UserAvatar.vue'
import { safeRedirect } from '../router-utils'
import { track } from '../rum'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { miniAppLaunch } from '../telegram/miniapp'
import { miniAppLink } from '../telegram/startapp'
import TelegramLogin from '../telegram/TelegramLogin.vue'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

// null: loading; []: dev sign-in unavailable on this instance.
const devUsers = ref<DevUser[] | null>(null)
const busy = ref<number | null>(null)
const failed = ref(false)
const cfg = useConfigStore()
const bot = ref<string | null>(null)
// Inside Telegram the sign-in is automatic; reaching this page there means
// it was rejected, and the widget would not work in a WebView anyway.
const inMiniApp = miniAppLaunch() !== null

// On a phone the widget means a second tab, a phone number and a trip to
// Telegram and back, and it may get lost on the way: there the Mini App is
// offered first.
const { smAndDown } = useDisplay()
const appLink = computed(() => (bot.value ? miniAppLink(bot.value, safeRedirect(route.query.redirect)) : ''))

// The widget returns here with its signed fields next to ?redirect.
function widgetFields(): Record<string, string> | null {
  const q = route.query
  if (typeof q.hash !== 'string' || typeof q.id !== 'string') return null
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(q)) if (k !== 'redirect' && typeof v === 'string') out[k] = v
  return out
}

function signinQuery() {
  return route.query.redirect ? { redirect: route.query.redirect } : {}
}

const authUrl = () => window.location.origin + router.resolve({ name: 'signin', query: signinQuery() }).href

onMounted(async () => {
  const fields = widgetFields()
  const target = safeRedirect(route.query.redirect)
  track('signin_shown', {
    where: inMiniApp ? 'miniapp' : 'browser',
    to: target.startsWith('/join/') ? 'invite' : target.startsWith('/listings/') ? 'listing' : 'other',
    widget_returned: String(fields !== null),
  })
  if (fields) await signInTelegram(fields)
  try {
    const c = await cfg.load()
    bot.value = inMiniApp ? null : (c.telegram_bot_username ?? null)
    devUsers.value = c.dev ? await auth.devUsers() : []
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 404)) failed.value = true
    devUsers.value = []
  }
})

async function signInTelegram(fields: Record<string, string>) {
  failed.value = false
  try {
    await auth.signInWidget(fields)
    await router.replace(safeRedirect(route.query.redirect))
  } catch {
    if (!auth.banned) failed.value = true
    // Drop the used fields from the address bar.
    await router.replace({ name: 'signin', query: signinQuery() })
  }
}

async function signIn(u: DevUser) {
  busy.value = u.tg_id
  failed.value = false
  try {
    await auth.signInDev(u.tg_id)
    await router.replace(safeRedirect(route.query.redirect))
  } catch {
    if (!auth.banned) failed.value = true
  } finally {
    busy.value = null
  }
}
</script>

<template>
  <v-card class="mx-auto" max-width="480">
    <div class="d-flex justify-center pt-6">
      <img src="/logo.png" alt="" width="112" height="112" data-testid="signin-logo" />
    </div>
    <v-card-item class="text-center">
      <v-card-title class="text-h5">{{ $t('signin.title') }}</v-card-title>
      <v-card-subtitle>{{ $t('signin.tagline') }}</v-card-subtitle>
    </v-card-item>
    <v-card-text>
      <v-alert v-if="auth.banned" type="error" variant="tonal" class="mb-4">{{ $t('signin.banned') }}
        <div v-if="auth.banReason" data-testid="ban-reason">{{ $t('journal.reasonLabel') }}: {{ auth.banReason }}</div>
        <div class="mt-1">{{ $t('signin.bannedHelp') }}</div>
      </v-alert>
      <v-alert v-if="failed" type="error" variant="tonal" class="mb-4">{{ $t('errors.generic') }}</v-alert>
      <v-progress-linear v-if="devUsers === null" indeterminate color="primary" />

      <template v-else>
        <div v-if="bot" class="mb-4 d-flex ga-4" :class="smAndDown ? 'flex-column-reverse' : 'flex-column'">
          <div>
            <TelegramLogin :bot="bot" :auth-url="authUrl()" />
            <p class="text-caption text-medium-emphasis text-center mt-2">{{ $t('signin.widgetHint') }}</p>
          </div>
          <v-btn :href="appLink" :variant="smAndDown ? 'flat' : 'tonal'" color="primary" size="large" block :prepend-icon="mdiSend" data-testid="open-in-telegram" @click="track('signin_open_miniapp')">
            {{ $t('signin.openInTelegram') }}
          </v-btn>
        </div>
        <template v-if="devUsers.length > 0">
          <div class="text-subtitle-1 font-weight-medium">{{ $t('signin.devTitle') }}</div>
          <div class="text-body-2 text-medium-emphasis mb-2">{{ $t('signin.devHint') }}</div>
          <v-list lines="two" class="pa-0" data-testid="dev-users">
            <v-list-item
              v-for="u in devUsers"
              :key="u.tg_id"
              :title="u.display_name"
              :subtitle="(u.username ? '@' + u.username : 'id ' + u.tg_id) + ' · ' + u.language"
              :disabled="busy !== null"
              rounded="lg"
              data-testid="dev-user"
              @click="signIn(u)"
            >
              <template #prepend>
                <UserAvatar :name="u.display_name" />
              </template>
              <template v-if="busy === u.tg_id" #append>
                <v-progress-circular indeterminate size="20" width="2" />
              </template>
            </v-list-item>
          </v-list>
        </template>
        <v-alert v-else-if="!bot" type="info" variant="tonal" data-testid="signin-unavailable">
          {{ $t(inMiniApp ? 'signin.miniAppFailed' : 'signin.unavailable') }}
        </v-alert>
      </template>
      <p class="text-caption text-center mt-4"><router-link :to="{ name: 'privacy' }" class="text-medium-emphasis" data-testid="privacy-link">{{ $t('nav.privacy') }}</router-link></p>
    </v-card-text>
  </v-card>
</template>
