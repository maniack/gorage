<script setup lang="ts">
import { mdiServerNetwork } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Community } from '../api/types'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { type Backup, backupsApi } from './api'
import CopyField from './CopyField.vue'
import RescuersCard from './RescuersCard.vue'
import LoadError from '../components/LoadError.vue'

// Where a community's data is kept besides this server. Members see the
// connected servers; the owner also connects and disconnects them.
const props = defineProps<{ community: Community }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = backupsApi(auth.api)

const backups = ref<Backup[] | null>(null)
const failed = ref(false)
const busy = ref(false)
const isOwner = computed(() => props.community.membership?.role === 'owner' && props.community.membership.status === 'active')
const connected = computed(() => backups.value?.filter((b) => b.status === 'connected') ?? [])
const problems = computed(() => connected.value.filter((b) => b.copy_problem))
const pending = computed(() => backups.value?.find((b) => ['requested', 'approved', 'offered'].includes(b.status)))

const code = ref('')
const codeUntil = ref('')
const reply = ref('')
const replyError = ref('')

async function load() {
  failed.value = false
  try {
    backups.value = await api.list(props.community.id)
  } catch {
    failed.value = true
  }
}
onMounted(load)

async function run(fn: () => Promise<unknown>) {
  busy.value = true
  try {
    await fn()
    await load()
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}

const request = () => run(() => api.request(props.community.id))
const makeCode = (id: number) =>
  run(async () => {
    const r = await api.code(id)
    code.value = r.code
    codeUntil.value = r.expires_at
    reply.value = replyError.value = ''
  })
const confirmReply = (id: number) =>
  run(async () => {
    replyError.value = ''
    try {
      await api.confirm(id, reply.value.trim())
      code.value = reply.value = ''
      ui.notify(t('backups.connectedNow'))
    } catch (e) {
      if (e instanceof ApiError && e.code === 'validation_failed') replyError.value = t('backups.wrongReply')
      else if (e instanceof ApiError && e.status === 409) replyError.value = t('backups.notAcceptedYet')
      else throw e
    }
  })

const leaving = ref<Backup | null>(null)
const disconnect = (id: number) =>
  run(async () => {
    await api.disconnect(id)
    leaving.value = null
    code.value = ''
  })
</script>

<template>
  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!backups" indeterminate color="primary" />
  <template v-else>
    <v-card class="mb-4" :title="$t('backups.title')">
      <v-card-text class="text-body-medium">{{ $t(connected.length ? 'backups.about' : 'backups.none') }}</v-card-text>
      <v-list v-if="connected.length" lines="two">
        <v-list-item v-for="b in connected" :key="b.id" :prepend-icon="mdiServerNetwork" data-testid="backup">
          <v-list-item-title>{{ b.server?.name }}</v-list-item-title>
          <v-list-item-subtitle>
            <a :href="b.server?.url" target="_blank" rel="noopener noreferrer">{{ b.server?.url }}</a>
          </v-list-item-subtitle>
          <v-list-item-subtitle>
            {{ b.copied_at ? $t('backups.copiedAt', { date: formatDateTime(b.copied_at, locale) }) : $t('backups.notCopied') }}
          </v-list-item-subtitle>
          <template v-if="isOwner" #append>
            <v-btn variant="text" size="small" color="error" data-testid="backup-disconnect" @click="leaving = b">{{ $t('backups.disconnect') }}</v-btn>
          </template>
        </v-list-item>
      </v-list>
      <v-card-text v-for="b in problems" :key="b.id" class="pt-0">
        <v-alert type="warning" variant="tonal" density="compact" data-testid="copy-problem">{{ b.server?.name }}: {{ $t(`backups.problem.${b.copy_problem}`) }}</v-alert>
      </v-card-text>
      <v-card-actions v-if="isOwner && !pending" class="px-4 pb-4">
        <v-btn color="primary" variant="flat" :loading="busy" data-testid="backup-request" @click="request">{{ $t('backups.add') }}</v-btn>
      </v-card-actions>
    </v-card>

    <RescuersCard v-if="connected.length || (isOwner && pending)" :community="community" :is-owner="isOwner" />

    <v-card v-if="isOwner && pending" :title="$t('backups.connecting')" data-testid="backup-pending">
      <v-card-text v-if="pending.status === 'requested'">{{ $t('backups.waitAdmin') }}</v-card-text>
      <v-card-text v-else class="d-flex flex-column ga-4">
        <div>
          <div class="font-weight-medium mb-2">{{ $t('backups.step1') }}</div>
          <CopyField v-if="code" :label="$t('backups.code')" :value="code" data-testid="backup-code" />
          <div v-if="code" class="text-body-medium text-medium-emphasis mt-1">{{ $t('backups.codeUntil', { date: formatDateTime(codeUntil, locale) }) }}</div>
          <v-btn :variant="code ? 'text' : 'flat'" color="primary" class="mt-2" :loading="busy" data-testid="backup-make-code" @click="makeCode(pending.id)">
            {{ $t(code || pending.status === 'offered' ? 'backups.newCode' : 'backups.makeCode') }}
          </v-btn>
        </div>
        <v-form @submit.prevent="confirmReply(pending.id)">
          <div class="font-weight-medium mb-2">{{ $t('backups.step2') }}</div>
          <v-text-field v-model="reply" :label="$t('backups.reply')" placeholder="XXXX-XXXX-XXXX-XXXX" :error-messages="replyError" autocomplete="off" data-testid="backup-reply" />
          <v-btn type="submit" color="primary" variant="flat" :disabled="!reply.trim()" :loading="busy" data-testid="backup-confirm">{{ $t('backups.connect') }}</v-btn>
        </v-form>
      </v-card-text>
      <v-card-actions class="px-4 pb-4">
        <v-btn variant="text" data-testid="backup-cancel" @click="disconnect(pending.id)">{{ $t('common.cancel') }}</v-btn>
      </v-card-actions>
    </v-card>

    <v-dialog :model-value="!!leaving" max-width="440" @update:model-value="leaving = null">
      <v-card v-if="leaving" :title="$t('backups.disconnectTitle', { name: leaving.server?.name })">
        <v-card-text>{{ $t('backups.disconnectText') }}</v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn variant="text" @click="leaving = null">{{ $t('common.cancel') }}</v-btn>
          <v-btn color="error" variant="flat" :loading="busy" data-testid="backup-disconnect-confirm" @click="disconnect(leaving.id)">{{ $t('backups.disconnect') }}</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </template>
</template>
