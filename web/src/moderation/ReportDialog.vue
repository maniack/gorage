<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { moderationApi } from './api'

// Reporting a listing or a user. With several possible communities the
// reporter picks whose moderators should look; otherwise the server picks.
const props = defineProps<{ targetType: 'listing' | 'user'; targetId: number; communities?: { id: number; title: string }[] }>()
const open = defineModel<boolean>({ required: true })
const { t } = useI18n()
const ui = useUiStore()
const api = moderationApi(useAuthStore().api)
const reason = ref('')
const community = ref<number | null>(null)
const busy = ref(false)
const choices = computed(() => (props.communities ?? []).map((c) => ({ value: c.id, title: c.title })))
watch(open, (v) => {
  if (v) {
    reason.value = ''
    community.value = choices.value[0]?.value ?? null
  }
})

async function send() {
  busy.value = true
  try {
    await api.report({ target_type: props.targetType, target_id: props.targetId, reason: reason.value.trim(), ...(community.value ? { community_id: community.value } : {}) })
    open.value = false
    ui.notify(t('report.sent'))
  } catch (e) {
    ui.notify(e instanceof ApiError && e.status === 409 ? t('report.duplicate') : t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-dialog v-model="open" max-width="480">
    <v-card :title="$t(targetType === 'listing' ? 'report.listingTitle' : 'report.userTitle')" :subtitle="$t('report.hint')">
      <v-card-text class="d-flex flex-column ga-3">
        <v-select v-if="choices.length > 1" v-model="community" :items="choices" :label="$t('report.community')" variant="outlined" density="comfortable" hide-details />
        <v-textarea v-model="reason" :label="$t('report.reason')" rows="3" auto-grow maxlength="1000" variant="outlined" autofocus data-testid="report-reason" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="open = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :disabled="!reason.trim()" :loading="busy" data-testid="report-send" @click="send">{{ $t('report.send') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
