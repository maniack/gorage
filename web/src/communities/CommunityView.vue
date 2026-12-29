<script setup lang="ts">
import { mdiAccountMultipleOutline, mdiCogOutline, mdiEmailOutline, mdiNotebookOutline, mdiServerNetwork, mdiShieldAccountOutline } from '@mdi/js'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import type { Community } from '../api/types'
import ConsentCard from '../federation/ConsentCard.vue'
import LeadClaim from '../federation/LeadClaim.vue'
import MovedBanner from '../federation/MovedBanner.vue'
import BackupsPanel from '../federation/BackupsPanel.vue'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { communitiesApi } from './api'
import InvitesPanel from './InvitesPanel.vue'
import JournalPanel from './JournalPanel.vue'
import MembersPanel from './MembersPanel.vue'
import ModerationPanel from '../moderation/ModerationPanel.vue'
import OwnershipOffer from './OwnershipOffer.vue'
import SettingsPanel from './SettingsPanel.vue'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ id: string }>()
const auth = useAuthStore()
const cfg = useConfigStore()
void cfg.load().catch(() => undefined)
const route = useRoute()
const router = useRouter()
const api = communitiesApi(auth.api)

const community = ref<Community | null>(null)
const missing = ref(false)
const failed = ref(false)

async function load() {
  missing.value = failed.value = false
  try {
    community.value = await api.get(Number(props.id))
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else failed.value = true
  }
}
onMounted(load)

const active = computed(() => community.value?.membership?.status === 'active')
const pending = computed(() => community.value?.membership?.status === 'pending')
const isOwner = computed(() => active.value && community.value?.membership?.role === 'owner')

const backups = computed(() => active.value && !!cfg.config?.federation && !community.value?.moved)

// The tab lives in the URL so links and the back button keep it.
const isModerator = computed(() => active.value && (community.value?.membership?.role === 'moderator' || community.value?.membership?.role === 'owner'))
const tabs = computed(() => ['members', 'invites', ...(active.value ? ['journal'] : []), ...(backups.value ? ['backups'] : []), ...(isModerator.value ? ['moderation'] : []), ...(isOwner.value ? ['settings'] : [])])
const tab = computed({
  get: () => (typeof route.query.tab === 'string' && tabs.value.includes(route.query.tab) ? route.query.tab : 'members'),
  set: (v) => void router.replace({ query: { ...route.query, tab: v === 'members' ? undefined : v } }),
})
watch(() => props.id, load)

// A new owner is asked for their own rescue key on the Backup page.
async function becameOwner() {
  await load()
  if (backups.value) tab.value = 'backups'
}
</script>

<template>
  <v-empty-state v-if="missing" :title="$t('communities.notFound')">
    <template #actions>
      <v-btn variant="tonal" color="primary" :to="{ name: 'communities' }">{{ $t('communities.back') }}</v-btn>
    </template>
  </v-empty-state>
  <LoadError v-else-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!community" indeterminate color="primary" />

  <template v-else>
    <div class="mb-4">
      <h1 class="text-headline-small" data-testid="community-name">{{ community.title }}</h1>
      <div class="text-body-medium text-medium-emphasis">
        {{ $t('communities.members', community.member_count) }} · {{ $t(`policy.${community.invite_policy}.title`) }}
        <template v-if="community.membership"> · {{ $t(`role.${community.membership.role}`) }}</template>
      </div>
      <p v-if="community.description" class="mt-2">{{ community.description }}</p>
    </div>

    <MovedBanner v-if="community.moved" :community-id="community.id" />
    <LeadClaim v-else-if="isOwner && backups" :community-id="community.id" @decided="load" />
    <OwnershipOffer :community="community" :backups="backups" @changed="load" @accepted="becameOwner" />
    <ConsentCard v-if="backups" :community-id="community.id" :always="tab === 'backups'" />

    <v-alert v-if="pending" type="info" variant="tonal" data-testid="pending-notice">{{ $t('communities.pendingNotice') }}</v-alert>

    <template v-else>
      <v-tabs v-model="tab" color="primary" class="mb-4">
        <v-tab value="members" :prepend-icon="mdiAccountMultipleOutline">{{ $t('communities.tabMembers') }}</v-tab>
        <v-tab value="invites" :prepend-icon="mdiEmailOutline" data-testid="tab-invites">{{ $t('communities.tabInvites') }}</v-tab>
        <v-tab v-if="active" value="journal" :prepend-icon="mdiNotebookOutline" data-testid="tab-journal">{{ $t('journal.tab') }}</v-tab>
        <v-tab v-if="backups" value="backups" :prepend-icon="mdiServerNetwork" data-testid="tab-backups">{{ $t('backups.tab') }}</v-tab>
        <v-tab v-if="isModerator" value="moderation" :prepend-icon="mdiShieldAccountOutline" data-testid="tab-moderation">{{ $t('communities.tabModeration') }}</v-tab>
        <v-tab v-if="isOwner" value="settings" :prepend-icon="mdiCogOutline" data-testid="tab-settings">{{ $t('communities.tabSettings') }}</v-tab>
      </v-tabs>
      <MembersPanel v-if="tab === 'members'" :community="community" @changed="load" />
      <InvitesPanel v-else-if="tab === 'invites'" :community="community" />
      <JournalPanel v-else-if="tab === 'journal'" :community="community" />
      <BackupsPanel v-else-if="tab === 'backups'" :community="community" />
      <ModerationPanel v-else-if="tab === 'moderation'" :community="community" @changed="load" />
      <SettingsPanel v-else-if="tab === 'settings'" :community="community" @saved="(c) => (community = c)" />
    </template>
  </template>
</template>
