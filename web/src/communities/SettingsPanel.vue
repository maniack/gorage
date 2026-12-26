<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Community, InvitePolicy } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { communitiesApi } from './api'
import PolicySelect from './PolicySelect.vue'

const props = defineProps<{ community: Community }>()
const emit = defineEmits<{ saved: [Community] }>()
const { t } = useI18n()
const ui = useUiStore()
const api = communitiesApi(useAuthStore().api)

const title = ref(props.community.title)
const description = ref(props.community.description)
const policy = ref<InvitePolicy>(props.community.invite_policy)
const quota = ref(props.community.invite_quota)
const busy = ref(false)

async function save() {
  busy.value = true
  try {
    emit('saved', await api.update(props.community.id, { title: title.value.trim(), description: description.value.trim(), invite_policy: policy.value, invite_quota: quota.value }))
    ui.notify(t('settings.saved'))
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card>
    <v-form @submit.prevent="save">
      <v-card-text class="d-flex flex-column ga-3">
        <v-text-field v-model="title" :label="$t('communities.title')" maxlength="100" data-testid="settings-title" />
        <v-textarea v-model="description" :label="$t('communities.description')" rows="2" auto-grow maxlength="2000" variant="outlined" />
        <PolicySelect v-model="policy" />
        <v-switch v-model="quota" color="primary" inset hide-details="auto" :label="$t('communities.inviteQuota')" :hint="$t('communities.inviteQuotaHint')" persistent-hint data-testid="settings-quota" />
      </v-card-text>
      <v-card-actions class="px-4 pb-4">
        <v-spacer />
        <v-btn type="submit" color="primary" variant="flat" :disabled="!title.trim()" :loading="busy" data-testid="settings-save">{{ $t('common.save') }}</v-btn>
      </v-card-actions>
    </v-form>
  </v-card>
</template>
