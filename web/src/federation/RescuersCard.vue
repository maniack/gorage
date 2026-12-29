<script setup lang="ts">
import { mdiKeyOutline } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Community, Member } from '../api/types'
import { communitiesApi } from '../communities/api'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { backupsApi, type Rescuer } from './api'

// Who can open the locked copies. Members see it, because a rescue key opens
// everybody's data; the owner appoints, and each rescuer gives their own key.
const props = defineProps<{ community: Community; isOwner: boolean }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = backupsApi(auth.api)

const rescuers = ref<Rescuer[]>([])
const serverCode = ref('')
const members = ref<Member[]>([])
const chosen = ref<number | null>(null)
const busy = ref(false)
const publicKey = ref('')
const keyError = ref('')
const editing = ref(false)

const me = computed(() => rescuers.value.find((r) => r.user_id === auth.me?.id))
const candidates = computed(() =>
  members.value.filter((m) => m.status === 'active' && !rescuers.value.some((r) => r.user_id === m.user_id)).map((m) => ({ value: m.user_id, title: m.display_name })),
)

async function run(fn: () => Promise<unknown>) {
  busy.value = true
  try {
    await fn()
    const r = await api.rescuers(props.community.id)
    rescuers.value = r.rescuers
    serverCode.value = r.server_code
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
onMounted(() =>
  run(async () => {
    if (props.isOwner) members.value = await communitiesApi(auth.api).members(props.community.id)
  }),
)

const appoint = () =>
  run(async () => {
    if (chosen.value === null) return
    await api.setRescuer(props.community.id, chosen.value, true)
    chosen.value = null
  })
const dismiss = (r: Rescuer) => run(() => api.setRescuer(props.community.id, r.user_id, false))
const saveKey = () =>
  run(async () => {
    keyError.value = ''
    try {
      await api.setRescueKey(props.community.id, publicKey.value.trim())
      publicKey.value = ''
      editing.value = false
      ui.notify(t('settings.saved'))
    } catch (e) {
      if (!(e instanceof ApiError && e.code === 'validation_failed')) throw e
      keyError.value = t(publicKey.value.trim().toUpperCase().startsWith('AGE-SECRET-KEY') ? 'backups.secretKey' : 'backups.badKey')
    }
  })
</script>

<template>
  <v-card class="mb-4" :title="$t('backups.rescuers')">
    <v-card-text class="text-body-medium">{{ $t('backups.rescuersHint') }}</v-card-text>
    <v-list>
      <v-list-item v-for="r in rescuers" :key="r.user_id" :prepend-icon="mdiKeyOutline" :title="r.display_name" class="stack-append" data-testid="rescuer">
        <v-list-item-subtitle>
          {{ $t(`role.${r.role}`) }} · {{ r.key_added_at ? $t('backups.keyAdded', { date: formatDate(r.key_added_at, locale) }) : $t('backups.noKey') }}
        </v-list-item-subtitle>
        <template v-if="r.role !== 'owner' && (isOwner || r.user_id === auth.me?.id)" #append>
          <v-btn variant="text" size="small" color="error" data-testid="rescuer-dismiss" @click="dismiss(r)">{{ $t('backups.dismiss') }}</v-btn>
        </template>
      </v-list-item>
    </v-list>
    <v-card-text v-if="isOwner && candidates.length" class="d-flex flex-wrap ga-2 align-center">
      <v-select v-model="chosen" :items="candidates" :label="$t('backups.appointWho')" hide-details density="comfortable" variant="outlined" class="who" data-testid="rescuer-select" />
      <v-btn color="primary" variant="tonal" :disabled="chosen === null" :loading="busy" data-testid="rescuer-appoint" @click="appoint">{{ $t('backups.appoint') }}</v-btn>
    </v-card-text>
    <v-card-text v-if="me">
      <v-btn v-if="me.key_added_at && !editing" variant="text" size="small" @click="editing = true">{{ $t('backups.replaceKey') }}</v-btn>
      <v-form v-else data-testid="rescue-key-form" @submit.prevent="saveKey">
        <p class="text-body-medium mb-1">{{ $t('backups.keyHow') }}</p>
        <pre class="command mb-3">gorage rescue-key create --server {{ serverCode }} rescue.key</pre>
        <v-textarea v-model="publicKey" :label="$t('backups.publicKey')" placeholder="age1…" rows="2" :error-messages="keyError" autocomplete="off" spellcheck="false" data-testid="rescue-key" />
        <v-btn type="submit" color="primary" variant="flat" :disabled="!publicKey.trim()" :loading="busy">{{ $t('common.save') }}</v-btn>
      </v-form>
    </v-card-text>
  </v-card>
</template>

<style scoped>
.who {
  flex: 1 1 220px;
}
.command {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  white-space: pre-wrap;
}
</style>
