<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { WaitingDeletion } from '../api/types'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { moderationApi } from './api'

// The instance admin's side: banned people who ask to be erased.
const { t, locale } = useI18n()
const ui = useUiStore()
const api = moderationApi(useAuthStore().api)
const requests = ref<WaitingDeletion[]>([])
const failed = ref(false)
const busy = ref(false)
const answer = ref<{ request: WaitingDeletion; approve: boolean; reason: string } | null>(null)

async function load() {
  failed.value = false
  try {
    requests.value = await api.deletionRequests()
  } catch {
    failed.value = true
  }
}
onMounted(load)

async function send() {
  if (!answer.value) return
  busy.value = true
  try {
    await api.answerDeletion(answer.value.request.user_id, answer.value.approve, answer.value.reason.trim())
    answer.value = null
    await load()
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    ui.notify(t(code === 'open_deals' ? 'deletions.openDeals' : code === 'owns_community' ? 'deletions.owner' : 'errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card v-if="requests.length || failed" class="mt-4" :title="$t('deletions.title')" data-testid="deletion-requests">
    <v-card-text v-if="failed">
      {{ $t('errors.generic') }} <v-btn size="small" variant="text" @click="load">{{ $t('common.retry') }}</v-btn>
    </v-card-text>
    <v-card-text v-for="r in requests" :key="r.user_id" class="pt-0" data-testid="deletion-request">
      <v-divider class="mb-3" />
      <router-link :to="{ name: 'profile', params: { id: r.user_id } }" class="font-weight-medium">{{ r.display_name }}</router-link>
      <div>{{ $t('deletions.asked', { date: formatDate(r.created_at, locale) }) }}</div>
      <div>{{ $t('deletions.banned', { date: formatDate(r.banned_at, locale), reason: r.ban_reason || $t('journal.noReason') }) }}</div>
      <div v-if="r.open_reports" class="text-error font-weight-medium" data-testid="deletion-reports">{{ $t('deletions.reports', { n: r.open_reports }) }}</div>
      <div v-if="r.message" class="message my-2">«{{ r.message }}»</div>
      <div class="d-flex flex-wrap ga-2 mt-2">
        <v-btn size="small" variant="tonal" data-testid="deletion-refuse" @click="answer = { request: r, approve: false, reason: '' }">{{ $t('deletions.refuse') }}</v-btn>
        <v-btn size="small" variant="tonal" color="error" data-testid="deletion-approve" @click="answer = { request: r, approve: true, reason: '' }">{{ $t('deletions.approve') }}</v-btn>
      </div>
    </v-card-text>
  </v-card>
  <v-dialog :model-value="!!answer" max-width="460" @update:model-value="answer = null">
    <v-card v-if="answer" :title="$t(answer.approve ? 'deletions.approveTitle' : 'deletions.refuseTitle')" :subtitle="answer.request.display_name">
      <v-card-text>
        <p v-if="answer.approve">{{ $t('deletions.approveText') }}</p>
        <v-textarea v-else v-model="answer.reason" :label="$t('journal.reasonLabel')" :hint="$t('deletions.refuseHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="deletion-refusal" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="answer = null">{{ $t('common.cancel') }}</v-btn>
        <v-btn :color="answer.approve ? 'error' : 'primary'" variant="flat" :disabled="!answer.approve && !answer.reason.trim()" :loading="busy" data-testid="deletion-answer" @click="send">
          {{ $t(answer.approve ? 'deletions.approve' : 'deletions.refuse') }}
        </v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<style scoped>
.message {
  white-space: pre-line;
  word-break: break-word;
}
</style>
