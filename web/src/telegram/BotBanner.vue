<script setup lang="ts">
import { mdiSend } from '@mdi/js'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { openTelegram } from './miniapp'
import { botLink } from './startapp'

// Notifications need the user to have started the bot (DESIGN §8); until
// then this banner offers the link. Dismissal is remembered on the device;
// Settings keeps the link.
const DISMISS_KEY = 'gorage.botBannerDismissed'

const auth = useAuthStore()
const cfg = useConfigStore()
const dismissed = ref(readDismissed())

const link = computed(() => (cfg.config?.telegram_bot_username ? botLink(cfg.config.telegram_bot_username) : null))
const visible = computed(() => link.value !== null && auth.me !== null && !auth.me.bot_started && !dismissed.value)

function readDismissed(): boolean {
  try {
    return localStorage.getItem(DISMISS_KEY) === '1'
  } catch {
    return false
  }
}

function dismiss() {
  dismissed.value = true
  try {
    localStorage.setItem(DISMISS_KEY, '1')
  } catch {
    // not persisted; hidden for this page load
  }
}

function open(e: MouseEvent) {
  if (link.value && openTelegram(link.value)) e.preventDefault()
}

// Coming back from Telegram after /start: pick up bot_started.
function onVisible() {
  if (document.visibilityState === 'visible' && auth.me && !auth.me.bot_started) void auth.refreshMe()
}
onMounted(() => document.addEventListener('visibilitychange', onVisible))
onBeforeUnmount(() => document.removeEventListener('visibilitychange', onVisible))
</script>

<template>
  <v-alert
    v-if="visible"
    type="info"
    variant="tonal"
    density="compact"
    closable
    class="mb-4"
    data-testid="bot-banner"
    @click:close="dismiss"
  >
    <!-- Below the text on a phone: beside it, the button leaves no room to read. -->
    <div class="d-flex flex-wrap align-center ga-2">
      <span class="text">{{ $t('telegram.bannerText') }}</span>
      <v-btn
        :href="link!"
        target="_blank"
        rel="noopener"
        variant="text"
        color="primary"
        :prepend-icon="mdiSend"
        data-testid="bot-banner-link"
        @click="open"
      >
        {{ $t('telegram.startBot') }}
      </v-btn>
    </div>
  </v-alert>
</template>

<style scoped>
.text {
  flex: 1 1 260px;
}
</style>
