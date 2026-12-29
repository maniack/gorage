<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { moderationApi } from './api'

const props = defineProps<{ userId: number }>()
const banned = defineModel<boolean>({ required: true })
const { t } = useI18n()
const ui = useUiStore()
const api = moderationApi(useAuthStore().api)
const asking = ref(false)
const busy = ref(false)
const reason = ref('')

async function change(on: boolean) {
  busy.value = true
  try {
    await (on ? api.ban(props.userId, reason.value.trim()) : api.unban(props.userId))
    banned.value = on
    asking.value = false
    reason.value = ''
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-btn v-if="banned" variant="tonal" size="small" :loading="busy" data-testid="ban" @click="change(false)">{{ $t('profile.unban') }}</v-btn>
  <v-btn v-else color="error" variant="tonal" size="small" data-testid="ban" @click="asking = true">{{ $t('profile.ban') }}</v-btn>
  <v-dialog v-model="asking" max-width="460">
    <v-card :title="$t('profile.banTitle')">
      <v-card-text>
        <p class="mb-3">{{ $t('profile.banText') }}</p>
        <v-textarea v-model="reason" :label="$t('journal.reasonLabel')" :hint="$t('profile.banReasonHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="ban-reason-input" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="asking = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :disabled="!reason.trim()" :loading="busy" data-testid="ban-confirm" @click="change(true)">{{ $t('profile.ban') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
