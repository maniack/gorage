<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { type Backup, type BackupOffer, backupsApi, type ServerBackups } from './api'
import CopyField from './CopyField.vue'
import IntroduceSwitch from './IntroduceSwitch.vue'

// The instance admin's side: requests of local owners, and communities this
// server keeps for others.
const { t, locale } = useI18n()
const ui = useUiStore()
const api = backupsApi(useAuthStore().api)

const data = ref<ServerBackups | null>(null)
const busy = ref(false)
const code = ref('')
const codeError = ref('')
const offer = ref<BackupOffer | null>(null)

async function run(fn: () => Promise<unknown>) {
  busy.value = true
  try {
    await fn()
    data.value = await api.server()
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
onMounted(() => run(async () => undefined))

const use = (accept: boolean) =>
  run(async () => {
    codeError.value = ''
    try {
      offer.value = await api.accept(code.value.trim(), accept)
      if (accept) code.value = ''
    } catch (e) {
      offer.value = null
      if (e instanceof ApiError && e.code === 'validation_failed') codeError.value = t('backups.badCode')
      else if (e instanceof ApiError && e.code === 'server_unreachable') codeError.value = t('backups.unreachable')
      else throw e
    }
  })
const approve = (b: Backup) => run(() => api.approve(b.id))
const deleting = ref<Backup | null>(null)
const deleteCopy = (b: Backup) =>
  run(async () => {
    await api.deleteCopy(b.id)
    deleting.value = null
  })
const drop = (b: Backup) => run(() => api.disconnect(b.id))
</script>

<template>
  <v-card class="mt-4" :title="$t('backups.serverTitle')" data-testid="server-backups">
    <v-card-text>
      <p class="text-body-medium mb-4">{{ $t('backups.serverHint') }}</p>
      <v-form v-if="!offer" @submit.prevent="use(false)">
        <v-text-field v-model="code" :label="$t('backups.code')" :error-messages="codeError" autocomplete="off" data-testid="offer-code" />
        <v-btn type="submit" color="primary" variant="flat" :disabled="!code.trim()" :loading="busy" data-testid="offer-look">{{ $t('backups.look') }}</v-btn>
      </v-form>
      <v-alert v-else-if="!offer.reply_code" type="info" variant="tonal" data-testid="offer">
        <div class="font-weight-medium">{{ $t('backups.offer', { community: offer.community, server: offer.server.name }) }}</div>
        <div class="text-body-medium">{{ offer.server.url }} · {{ $t('communities.members', offer.members) }}</div>
        <div class="text-body-medium my-2">{{ $t('backups.offerHint') }}</div>
        <v-btn color="primary" variant="flat" size="small" :loading="busy" data-testid="offer-accept" @click="use(true)">{{ $t('backups.accept') }}</v-btn>
        <v-btn variant="text" size="small" @click="offer = null">{{ $t('common.cancel') }}</v-btn>
      </v-alert>
      <template v-else>
        <p class="mb-3">{{ $t('backups.passReply') }}</p>
        <CopyField :label="$t('backups.reply')" :value="offer.reply_code" data-testid="offer-reply" />
      </template>
    </v-card-text>
    <v-list v-if="data && (data.requested.length || data.kept.length)" lines="two">
      <template v-if="data.requested.length">
        <v-list-subheader>{{ $t('backups.requests') }}</v-list-subheader>
        <v-list-item v-for="b in data.requested" :key="b.id" :title="b.community" :subtitle="$t('backups.requestHint')" data-testid="backup-requested">
          <template #append>
            <v-btn variant="text" size="small" @click="drop(b)">{{ $t('backups.refuse') }}</v-btn>
            <v-btn variant="tonal" color="primary" size="small" :loading="busy" data-testid="backup-approve" @click="approve(b)">{{ $t('backups.allow') }}</v-btn>
          </template>
        </v-list-item>
      </template>
      <template v-if="data.kept.length">
        <v-list-subheader>{{ $t('backups.kept') }}</v-list-subheader>
        <v-list-item v-for="b in data.kept" :key="b.id" :title="b.community" data-testid="backup-kept">
          <v-list-item-subtitle>
            {{ b.server?.name }} · {{ $t(`backups.status.${b.status}`) }}
            <template v-if="b.status === 'accepted'"> · {{ $t('backups.reply') }}: {{ data.reply_code }}</template>
            <template v-else-if="b.copied_at"> · {{ $t('backups.copiedAt', { date: formatDateTime(b.copied_at, locale) }) }}</template>
            <template v-if="b.size"> · {{ $t('backups.size', { mb: Math.max(1, Math.round(b.size / 1048576)) }) }}</template>
          </v-list-item-subtitle>
          <template v-if="b.status === 'disconnected'" #append>
            <v-btn v-if="b.size" variant="text" size="small" color="error" data-testid="kept-delete" @click="deleting = b">{{ $t('backups.deleteCopy') }}</v-btn>
          </template>
          <template v-else-if="b.status !== 'leading'" #append>
            <v-btn variant="text" size="small" color="error" data-testid="kept-disconnect" @click="drop(b)">{{ $t('backups.disconnect') }}</v-btn>
          </template>
        </v-list-item>
      </template>
    </v-list>
    <v-divider />
    <v-card-text>
      <v-alert v-if="data?.introduce === null" type="info" variant="tonal" density="compact" class="mb-2" data-testid="introduce-ask">{{ $t('servers.introduceAsk') }}</v-alert>
      <IntroduceSwitch />
      <router-link :to="{ name: 'servers' }" class="d-block mt-3 text-body-medium">{{ $t('servers.title') }}</router-link>
    </v-card-text>
    <v-dialog :model-value="!!deleting" max-width="440" @update:model-value="deleting = null">
      <v-card v-if="deleting" :title="$t('backups.deleteTitle', { name: deleting.community })">
        <v-card-text>{{ $t('backups.deleteText') }}</v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn variant="text" @click="deleting = null">{{ $t('common.cancel') }}</v-btn>
          <v-btn color="error" variant="flat" :loading="busy" data-testid="kept-delete-confirm" @click="deleteCopy(deleting)">{{ $t('backups.deleteCopy') }}</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </v-card>
</template>
