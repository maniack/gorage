<script setup lang="ts">
import { mdiBellOutline } from '@mdi/js'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import { formatDateTime } from '../format'
import { htmlToText } from '../live/text'
import { useAuthStore } from '../stores/auth'

interface DevNotification {
  at: string
  user_id: number
  user_name: string
  language: string
  template: string
  text: string
  button_text: string
  button_path: string
}

const { locale } = useI18n()
const api = useAuthStore().api
const items = ref<DevNotification[] | null>(null)
const unavailable = ref(false)
let timer: ReturnType<typeof setInterval> | undefined

async function load() {
  try {
    items.value = (await api.get<{ notifications: DevNotification[] }>('/dev/notifications')).notifications
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) unavailable.value = true
  }
}
// The sink holds every user's notifications, so the page polls instead of
// listening to the viewer's own event stream.
onMounted(() => {
  void load()
  timer = setInterval(load, 3000)
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <h1 class="text-headline-small mb-1">{{ $t('dev.notifications') }}</h1>
  <p class="text-body-medium text-medium-emphasis mb-4">{{ $t('dev.notificationsHint') }}</p>
  <v-alert v-if="unavailable" type="info" variant="tonal">{{ $t('dev.unavailable') }}</v-alert>
  <v-progress-linear v-else-if="items === null" indeterminate color="primary" />
  <v-empty-state v-else-if="items.length === 0" :icon="mdiBellOutline" :title="$t('dev.empty')" />
  <v-card v-else>
    <v-list lines="three" data-testid="dev-notifications">
      <template v-for="(n, i) in items" :key="i">
        <v-divider v-if="i > 0" />
        <v-list-item data-testid="dev-notification">
          <v-list-item-title class="d-flex flex-wrap align-center ga-2">
            <span class="font-weight-medium">→ {{ n.user_name }}</span>
            <v-chip size="x-small" variant="tonal">{{ n.template }}</v-chip>
            <v-chip size="x-small" variant="outlined">{{ n.language }}</v-chip>
            <v-spacer />
            <span class="text-body-small text-medium-emphasis">{{ formatDateTime(n.at, locale) }}</span>
          </v-list-item-title>
          <div class="text-body-medium my-1">{{ htmlToText(n.text) }}</div>
          <v-btn size="small" variant="tonal" color="primary" :to="n.button_path">{{ n.button_text }}</v-btn>
        </v-list-item>
      </template>
    </v-list>
  </v-card>
</template>
