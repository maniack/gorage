<script setup lang="ts">
import { mdiAccountCancelOutline, mdiAlertOutline, mdiCheck, mdiEyeOffOutline, mdiImageMultipleOutline } from '@mdi/js'
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Community, Member, Report } from '../api/types'
import LoadError from '../components/LoadError.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { communitiesApi } from '../communities/api'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { moderationApi, type ModAction } from './api'

const props = defineProps<{ community: Community }>()
const emit = defineEmits<{ changed: [] }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = moderationApi(auth.api)
const communities = communitiesApi(auth.api)

const status = ref<'open' | 'closed'>('open')
const reports = ref<Report[] | null>(null)
const pending = ref<Member[]>([])
const failed = ref(false)
const busy = ref(false)
// Every decision goes through a dialog asking for the reason that the
// community journal publishes.
const confirm = ref<{ report: Report; action: ModAction; cascade: boolean; reason: string } | null>(null)
const ask = (report: Report, action: ModAction) => (confirm.value = { report, action, cascade: false, reason: '' })

async function load() {
  reports.value = null
  failed.value = false
  try {
    const [r, members] = await Promise.all([api.queue(props.community.id, status.value), communities.members(props.community.id)])
    reports.value = r
    pending.value = members.filter((m) => m.status === 'pending')
  } catch {
    failed.value = true
  }
}
onMounted(load)
watch(status, load)

async function resolve(r: Report, action: ModAction, cascade = false, reason = '') {
  busy.value = true
  try {
    await api.resolve(r.id, action, cascade, reason.trim())
    ui.notify(t(`moderation.done.${action}`))
    await load()
    emit('changed')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
    confirm.value = null
  }
}

async function decide(m: Member, approve: boolean) {
  busy.value = true
  try {
    await communities.setMember(props.community.id, m.user_id, { status: approve ? 'active' : 'suspended' })
    await load()
    emit('changed')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}

// Moderators act on members and the owner also on moderators (as on the server).
const canSuspend = (r: Report) =>
  r.member_status !== 'suspended' && r.member_role !== 'owner' && (r.member_role !== 'moderator' || props.community.membership?.role === 'owner')
</script>

<template>
  <v-card v-if="pending.length" class="mb-4" :title="$t('members.pendingTitle')" data-testid="moderation-pending">
    <v-list>
      <v-list-item v-for="m in pending" :key="m.user_id" class="stack-append" :title="m.display_name" :subtitle="$t('members.waiting')">
        <template #prepend><UserAvatar :name="m.display_name" :url="m.avatar_url" /></template>
        <template #append>
          <v-btn color="primary" variant="flat" size="small" class="mr-2" :disabled="busy" @click="decide(m, true)">{{ $t('members.approve') }}</v-btn>
          <v-btn variant="text" size="small" :disabled="busy" @click="decide(m, false)">{{ $t('members.reject') }}</v-btn>
        </template>
      </v-list-item>
    </v-list>
  </v-card>

  <div class="d-flex align-center mb-3">
    <h2 class="text-title-large">{{ $t('moderation.reports') }}</h2>
    <v-spacer />
    <v-btn-toggle v-model="status" mandatory divided variant="outlined" density="compact" color="primary">
      <v-btn value="open" data-testid="reports-open">{{ $t('moderation.open') }}</v-btn>
      <v-btn value="closed" data-testid="reports-closed">{{ $t('moderation.closed') }}</v-btn>
    </v-btn-toggle>
  </div>

  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="reports === null" indeterminate color="primary" />
  <v-card v-else-if="reports.length === 0" class="pa-6 text-center text-medium-emphasis">{{ $t(status === 'open' ? 'moderation.emptyOpen' : 'moderation.emptyClosed') }}</v-card>
  <v-card v-for="r in reports ?? []" :key="r.id" class="mb-3" data-testid="report">
    <v-card-item>
      <v-card-title class="text-wrap">
        <router-link v-if="r.listing" :to="{ name: 'listing', params: { id: r.target_id } }">«{{ r.listing.title }}»</router-link>
        <router-link v-else :to="{ name: 'profile', params: { id: r.target_id } }">{{ r.user?.name }}</router-link>
      </v-card-title>
      <v-card-subtitle>
        <template v-if="r.listing">{{ $t('moderation.seller') }}: <router-link :to="{ name: 'profile', params: { id: r.listing.seller_id } }">{{ r.listing.seller_name }}</router-link> · {{ $t(`listingState.${r.listing.status}`) }}</template>
        <template v-else>{{ $t('moderation.userReport') }}</template>
        <template v-if="r.member_status === 'suspended'"> · {{ $t('status.suspended') }}</template>
      </v-card-subtitle>
      <template #append>
        <v-chip v-if="r.status !== 'open'" size="small" variant="tonal" :color="r.status === 'actioned' ? 'success' : undefined">{{ $t(`moderation.status.${r.status}`) }}</v-chip>
      </template>
    </v-card-item>
    <v-card-text>
      <blockquote class="reason mb-2" data-testid="report-reason-text">{{ r.reason }}</blockquote>
      <div class="text-body-small text-medium-emphasis">
        {{ r.reporter.display_name ?? $t('person.member') }} · {{ formatDateTime(r.created_at, locale) }}
        <template v-if="r.resolver_name"> · {{ $t('moderation.resolvedBy', { name: r.resolver_name }) }}</template>
      </div>
      <v-alert v-if="r.photo_matches.length" type="warning" variant="tonal" density="compact" class="mt-3" :icon="mdiImageMultipleOutline" data-testid="photo-matches">
        <div class="font-weight-medium">{{ $t('moderation.photoMatches') }}</div>
        <div v-for="m in r.photo_matches" :key="m.listing_id">
          <router-link :to="{ name: 'listing', params: { id: m.listing_id } }">«{{ m.title }}»</router-link> — {{ m.seller_name ?? $t('person.seller') }}
        </div>
      </v-alert>
    </v-card-text>
    <v-card-actions v-if="r.status === 'open'" class="px-4 pb-4 flex-wrap ga-2">
      <v-btn
        v-if="r.listing && (r.listing.status === 'active' || r.listing.status === 'reserved')"
        color="error"
        variant="flat"
        size="small"
        :prepend-icon="mdiEyeOffOutline"
        :disabled="busy"
        data-testid="action-hide"
        @click="ask(r, 'hide_listing')"
      >
        {{ $t('moderation.hide') }}
      </v-btn>
      <v-btn v-if="canSuspend(r)" variant="tonal" size="small" :prepend-icon="mdiAlertOutline" :disabled="busy" data-testid="action-warn" @click="ask(r, 'warn_user')">{{ $t('warnings.warn') }}</v-btn>
      <v-btn v-if="canSuspend(r)" color="error" variant="tonal" size="small" :prepend-icon="mdiAccountCancelOutline" :disabled="busy" data-testid="action-suspend" @click="ask(r, 'suspend_user')">
        {{ $t(r.listing ? 'moderation.suspendSeller' : 'moderation.suspendUser') }}
      </v-btn>
      <v-btn variant="text" size="small" :prepend-icon="mdiCheck" :disabled="busy" data-testid="action-dismiss" @click="ask(r, 'dismiss')">{{ $t('moderation.dismiss') }}</v-btn>
    </v-card-actions>
  </v-card>

  <v-dialog :model-value="confirm !== null" max-width="460" @update:model-value="confirm = null">
    <v-card
      v-if="confirm"
      :title="
        confirm.action === 'suspend_user'
          ? $t('moderation.suspendTitle', { name: confirm.report.listing?.seller_name ?? confirm.report.user?.name })
          : $t(confirm.action === 'hide_listing' ? 'moderation.hide' : confirm.action === 'warn_user' ? 'warnings.warnTitle' : 'moderation.dismiss')
      "
    >
      <v-card-text>
        <template v-if="confirm.action === 'suspend_user'">
          {{ $t('members.suspendText') }}
          <v-checkbox v-model="confirm.cascade" :label="$t('moderation.cascade')" hide-details density="compact" class="mt-2 mb-2" />
        </template>
        <p v-if="confirm.action === 'warn_user'" class="mb-3">{{ $t('warnings.warnText') }}</p>
        <v-textarea v-model="confirm.reason" :label="$t('journal.reasonLabel')" :hint="$t('journal.reasonHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="mod-reason" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="confirm = null">{{ $t('common.cancel') }}</v-btn>
        <v-btn
          :color="confirm.action === 'dismiss' || confirm.action === 'warn_user' ? 'primary' : 'error'"
          :disabled="confirm.action === 'warn_user' && !confirm.reason.trim()"
          variant="flat"
          :loading="busy"
          data-testid="confirm-mod-action"
          @click="resolve(confirm.report, confirm.action, confirm.cascade, confirm.reason)"
          >{{ $t(confirm.action === 'suspend_user' ? 'members.suspend' : confirm.action === 'hide_listing' ? 'moderation.hide' : confirm.action === 'warn_user' ? 'warnings.warn' : 'moderation.dismiss') }}</v-btn
        >
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<style scoped>
:deep(a) {
  color: rgb(var(--v-theme-primary));
  text-decoration: none;
}
:deep(a:hover) {
  text-decoration: underline;
}
.reason {
  border-left: 3px solid rgba(var(--v-theme-error), 0.6);
  padding-left: 10px;
  white-space: pre-line;
}
</style>
