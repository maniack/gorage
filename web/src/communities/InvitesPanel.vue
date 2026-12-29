<script setup lang="ts">
import { mdiContentCopy, mdiLinkVariantPlus } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Community, Invite } from '../api/types'
import { formatDate } from '../format'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { communitiesApi, inviteLink } from './api'
import { canInvite, isModerator } from './tree'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ community: Community }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = communitiesApi(auth.api)

const invites = ref<Invite[] | null>(null)
const failed = ref(false)
const allowed = computed(() => canInvite(props.community))
const moderator = computed(() => isModerator(props.community.membership))

async function load() {
  failed.value = false
  try {
    invites.value = await api.invites(props.community.id)
  } catch {
    failed.value = true
  }
}
onMounted(load)

const durations = computed(() => [
  { value: 24, title: t('invites.day') },
  { value: 168, title: t('invites.week') },
  { value: 720, title: t('invites.month') },
])
const hours = ref(168)
const maxUses = ref(10)
const creating = ref(false)
const fresh = ref<Invite | null>(null)

async function create() {
  creating.value = true
  try {
    fresh.value = await api.createInvite(props.community.id, { expires_in_hours: hours.value, max_uses: maxUses.value })
    await load()
  } catch (e) {
    ui.notify(e instanceof ApiError && e.code === 'invite_quota_exhausted' ? t('invites.quotaExhausted') : t('errors.generic'), 'error')
  } finally {
    creating.value = false
  }
}

const quota = computed(() => props.community.invites)

async function copy(code: string) {
  try {
    await navigator.clipboard.writeText(inviteLink(code))
    ui.notify(t('invites.copied'))
  } catch {
    ui.notify(t('invites.copyFailed'), 'error')
  }
}

async function revoke(code: string) {
  try {
    await api.revokeInvite(code)
    if (fresh.value?.code === code) fresh.value = null
    await load()
    ui.notify(t('invites.revoked'))
  } catch {
    ui.notify(t('errors.generic'), 'error')
  }
}

const stateColor: Record<string, string> = { active: 'success', expired: 'grey', used_up: 'grey', revoked: 'error' }
</script>

<template>
  <v-card v-if="allowed" class="mb-4" :title="$t('invites.createTitle')" :subtitle="$t(community.invite_policy === 'approval' ? 'invites.approvalHint' : 'invites.hint')">
    <v-card-text>
      <v-alert v-if="quota" :type="quota.left ? 'info' : 'warning'" variant="tonal" density="compact" class="mb-4" data-testid="invite-quota">
        <div class="font-weight-medium">{{ $t('invites.quota', { left: quota.left, allowance: quota.allowance }) }}</div>
        <div class="text-body-medium">
          {{ $t('invites.quotaHint') }}
          <template v-if="!quota.left && quota.next_at">{{ $t('invites.quotaNext', { date: formatDate(quota.next_at, locale) }) }}</template>
        </div>
      </v-alert>
      <v-row dense align="center">
        <v-col cols="12" sm="5">
          <v-select v-model="hours" :items="durations" :label="$t('invites.validFor')" variant="outlined" density="comfortable" hide-details />
        </v-col>
        <v-col cols="12" sm="3">
          <v-text-field v-model.number="maxUses" type="number" min="1" max="100" :label="$t('invites.maxUses')" hide-details />
        </v-col>
        <v-col cols="12" sm="4">
          <v-btn
            color="primary"
            variant="flat"
            block
            size="large"
            :prepend-icon="mdiLinkVariantPlus"
            :loading="creating"
            :disabled="quota?.left === 0"
            data-testid="create-invite"
            @click="create"
          >
            {{ $t('invites.create') }}
          </v-btn>
        </v-col>
      </v-row>
      <v-text-field
        v-if="fresh"
        class="mt-4"
        :model-value="inviteLink(fresh.code)"
        :label="$t('invites.link')"
        readonly
        hide-details
        data-testid="fresh-link"
        :append-inner-icon="mdiContentCopy"
        @click:append-inner="copy(fresh.code)"
      />
    </v-card-text>
  </v-card>
  <v-alert v-else type="info" variant="tonal" class="mb-4">{{ $t('invites.notAllowed') }}</v-alert>

  <LoadError v-if="failed" @retry="load" />
  <v-card v-else-if="invites && invites.length" :title="moderator ? $t('invites.allTitle') : $t('invites.mineTitle')">
    <v-list lines="two" data-testid="invites">
      <v-list-item v-for="i in invites" :key="i.code" class="stack-append" data-testid="invite">
        <v-list-item-title class="text-mono text-wrap">#{{ i.uid }}<span class="d-none d-sm-inline"> · …/join/{{ i.code }}</span></v-list-item-title>
        <v-list-item-subtitle>
          {{ $t('invites.uses', { uses: i.uses, max: i.max_uses }) }} ·
          {{ $t('invites.until', { date: formatDateTime(i.expires_at, locale) }) }}
          <template v-if="moderator"> · {{ i.creator_name }}</template>
        </v-list-item-subtitle>
        <template #append>
          <v-chip size="small" variant="tonal" :color="stateColor[i.state]" class="mr-2">{{ $t(`invites.state.${i.state}`) }}</v-chip>
          <template v-if="i.state === 'active'">
            <v-btn :icon="mdiContentCopy" variant="text" size="small" :aria-label="$t('invites.copy')" @click="copy(i.code)" />
            <v-btn variant="text" size="small" color="error" data-testid="revoke" @click="revoke(i.code)">{{ $t('invites.revoke') }}</v-btn>
          </template>
        </template>
      </v-list-item>
    </v-list>
  </v-card>
</template>

<style scoped>
.text-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  overflow-wrap: anywhere;
}
</style>
