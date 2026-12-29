<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import ExportButton from './ExportButton.vue'

// All that is left of the app while the account waits to be erased.
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const router = useRouter()
const busy = ref(false)
const date = computed(() => (auth.me?.delete_at ? formatDate(auth.me.delete_at, locale.value) : ''))

const latest = computed(() => (auth.me?.delete_latest_at ? formatDate(auth.me.delete_latest_at, locale.value) : ''))
const held = computed(() => (auth.me?.delete_held_until ? formatDate(auth.me.delete_held_until, locale.value) : ''))

async function restore() {
  busy.value = true
  try {
    await auth.cancelDeletion()
    ui.notify(t('closing.restored'))
    await router.replace('/')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
async function signOut() {
  await auth.signOut().catch(() => undefined) // signed out locally either way
  await router.replace({ name: 'signin' })
}
</script>

<template>
  <v-card class="mx-auto" max-width="480" data-testid="closing">
    <v-card-item>
      <v-card-title class="text-headline-small text-wrap">{{ held ? $t('closing.heldTitle') : $t('closing.title', { date }) }}</v-card-title>
    </v-card-item>
    <v-card-text>
      <p v-if="held" class="mb-3" data-testid="closing-held">{{ $t('closing.held', { date: held }) }}</p>
      <v-alert v-else-if="latest" type="warning" variant="tonal" class="mb-3" data-testid="closing-reported">
        <span class="text-high-emphasis">{{ $t('closing.reported', { date: latest }) }}</span>
      </v-alert>
      {{ $t('closing.text') }}
    </v-card-text>
    <v-card-actions class="px-4 pb-4 flex-column ga-2">
      <v-btn color="primary" variant="flat" size="large" block :loading="busy" data-testid="closing-restore" @click="restore">{{ $t('closing.restore') }}</v-btn>
      <ExportButton block />
      <v-btn variant="text" block @click="signOut">{{ $t('menu.signOut') }}</v-btn>
      <router-link :to="{ name: 'privacy' }" class="text-body-small text-medium-emphasis">{{ $t('nav.privacy') }}</router-link>
    </v-card-actions>
  </v-card>
</template>
