<script setup lang="ts">
import { mdiAlertOutline } from '@mdi/js'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Warnings } from '../api/types'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { moderationApi } from './api'

// Warnings about a person: they see their own in the settings, staff see and
// give them on the profile. Nothing is shown to anybody else.
const props = defineProps<{ userId: number; own?: boolean }>()
const { t, locale } = useI18n()
const ui = useUiStore()
const api = moderationApi(useAuthStore().api)
const data = ref<Warnings | null>(null)
const busy = ref(false)
const asking = ref(false)
const reason = ref('')
const where = ref(0) // 0: the whole server

async function load() {
  // Not essential to the page around it: a failure only hides the card.
  data.value = await api.warnings(props.userId).catch(() => null)
}
onMounted(load)
watch(() => props.userId, load)

const places = computed(() => [
  ...(data.value?.can_warn_in ?? []).map((c) => ({ value: c.id, title: c.title })),
  ...(data.value?.can_warn_on_server ? [{ value: 0, title: t('warnings.server') }] : []),
])
function ask() {
  where.value = places.value[0]!.value
  reason.value = ''
  asking.value = true
}
async function run(fn: () => Promise<void>) {
  busy.value = true
  try {
    await fn()
    asking.value = false
    await load()
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card v-if="data && (data.warnings.length || places.length)" class="my-4" :title="$t(own ? 'warnings.mine' : 'warnings.title')" data-testid="warnings">
    <v-card-text v-if="own" class="pb-0">{{ $t('warnings.mineText') }}</v-card-text>
    <v-list v-if="data.warnings.length" lines="two">
      <v-list-item v-for="w in data.warnings" :key="w.id" :prepend-icon="mdiAlertOutline" data-testid="warning">
        <div class="reason">{{ w.reason }}</div>
        <div class="text-body-small text-medium-emphasis">{{ w.community ?? $t('warnings.server') }} · {{ formatDate(w.created_at, locale) }}</div>
        <v-btn v-if="w.withdrawable" size="small" variant="text" :loading="busy" data-testid="warning-withdraw" @click="run(() => api.withdrawWarning(w.id))">{{ $t('warnings.withdraw') }}</v-btn>
      </v-list-item>
    </v-list>
    <v-card-text v-else-if="!own" class="text-medium-emphasis pb-0">{{ $t('warnings.none') }}</v-card-text>
    <v-card-actions v-if="places.length" class="px-4 pb-4">
      <v-btn color="warning" variant="tonal" size="small" data-testid="warn" @click="ask"><span class="text-high-emphasis">{{ $t('warnings.warn') }}</span></v-btn>
    </v-card-actions>
  </v-card>
  <v-dialog v-model="asking" max-width="460">
    <v-card :title="$t('warnings.warnTitle')">
      <v-card-text>
        <p class="mb-3">{{ $t('warnings.warnText') }}</p>
        <v-select v-if="places.length > 1" v-model="where" :items="places" :label="$t('warnings.where')" variant="outlined" density="comfortable" data-testid="warn-where" />
        <v-textarea v-model="reason" :label="$t('journal.reasonLabel')" :hint="$t('warnings.reasonHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="warn-reason" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="asking = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="primary" variant="flat" :disabled="!reason.trim()" :loading="busy" data-testid="warn-confirm" @click="run(() => api.warn(userId, where || null, reason.trim()))">{{ $t('warnings.warn') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<style scoped>
.reason {
  white-space: pre-line;
  word-break: break-word;
}
</style>
