<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { DeletionRequest } from '../api/types'
import LoadError from '../components/LoadError.vue'
import { formatDate } from '../format'
import { moderationApi } from '../moderation/api'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import ExportButton from './ExportButton.vue'

// All that is left of the app for a banned person: the reason, their data and
// a request to delete it, which an administrator answers.
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const router = useRouter()
const api = moderationApi(auth.api)
const request = ref<DeletionRequest | null>(null)
const loaded = ref(false)
const failed = ref(false)
const busy = ref(false)
const asking = ref(false)
const message = ref('')

async function load() {
  failed.value = false
  try {
    request.value = await api.deletionRequest()
    loaded.value = true
  } catch {
    failed.value = true
  }
}
onMounted(load)

async function run(fn: () => Promise<void>) {
  busy.value = true
  try {
    await fn()
    asking.value = false
    message.value = ''
    await load()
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
  <v-card class="mx-auto" max-width="520" data-testid="banned">
    <v-card-item>
      <v-card-title class="text-headline-small text-wrap">{{ $t('banned.title') }}</v-card-title>
    </v-card-item>
    <v-card-text>
      <p v-if="auth.me?.banned?.reason" class="mb-3" data-testid="ban-reason"><b>{{ $t('journal.reasonLabel') }}:</b> {{ auth.me.banned.reason }}</p>
      <p>{{ $t('banned.text') }} <router-link :to="{ name: 'privacy' }">{{ $t('nav.privacy') }}</router-link></p>
    </v-card-text>
    <v-divider />
    <v-card-text>
      <LoadError v-if="failed" @retry="load" />
      <v-alert v-else-if="auth.me?.delete_at" type="info" variant="tonal" data-testid="deletion-approved">{{ $t('banned.approved') }}</v-alert>
      <template v-else-if="loaded">
        <v-alert v-if="request?.refused_at" type="warning" variant="tonal" class="mb-3" data-testid="deletion-refused">
          <span class="text-high-emphasis">{{ $t('banned.refused', { date: formatDate(request.refused_at, locale) }) }} {{ request.refusal }}</span>
        </v-alert>
        <template v-if="request && !request.refused_at">
          <p class="mb-2" data-testid="deletion-waiting">{{ $t('banned.waiting', { date: formatDate(request.created_at, locale) }) }}</p>
          <v-btn variant="text" size="small" :loading="busy" data-testid="deletion-withdraw" @click="run(api.withdrawDeletion)">{{ $t('banned.withdraw') }}</v-btn>
        </template>
        <v-form v-else-if="asking" @submit.prevent="run(() => api.askDeletion(message.trim()))">
          <p class="mb-3">{{ $t('banned.askText') }}</p>
          <v-textarea v-model="message" :label="$t('banned.message')" rows="3" auto-grow maxlength="1000" counter variant="outlined" data-testid="deletion-message" />
          <v-btn type="submit" color="error" variant="flat" :loading="busy" data-testid="deletion-send">{{ $t('banned.send') }}</v-btn>
          <v-btn variant="text" class="ml-2" @click="asking = false">{{ $t('common.cancel') }}</v-btn>
        </v-form>
        <v-btn v-else color="error" variant="text" data-testid="deletion-ask" @click="asking = true">{{ $t('banned.ask') }}</v-btn>
      </template>
    </v-card-text>
    <v-divider />
    <v-card-actions class="px-4 py-4 flex-column ga-2">
      <ExportButton block />
      <v-btn variant="text" block @click="signOut">{{ $t('menu.signOut') }}</v-btn>
    </v-card-actions>
  </v-card>
</template>
