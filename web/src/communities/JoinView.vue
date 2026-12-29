<script setup lang="ts">
import { mdiAccountGroupOutline, mdiLinkVariantOff } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import type { InvitePreview } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { communitiesApi } from './api'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ code: string }>()
const auth = useAuthStore()
const router = useRouter()
const api = communitiesApi(auth.api)

const preview = ref<InvitePreview | null>(null)
const problem = ref<'unavailable' | 'missing' | 'error' | null>(null)
const joining = ref(false)
const joinedPending = ref(false)

async function load() {
  problem.value = null
  try {
    preview.value = await api.preview(props.code)
  } catch (e) {
    problem.value = e instanceof ApiError ? (e.status === 410 ? 'unavailable' : e.status === 404 ? 'missing' : 'error') : 'error'
  }
}
onMounted(load)

const status = computed(() => preview.value?.membership?.status)

async function join() {
  if (!auth.signedIn) {
    await router.push({ name: 'signin', query: { redirect: `/join/${props.code}` } })
    return
  }
  joining.value = true
  try {
    const r = await api.accept(props.code)
    if (r.membership.status === 'pending') joinedPending.value = true
    else await router.push({ name: 'community', params: { id: r.community_id } })
  } catch (e) {
    problem.value = e instanceof ApiError && (e.status === 410 || e.status === 403) ? 'unavailable' : 'error'
  } finally {
    joining.value = false
  }
}
</script>

<template>
  <v-card class="mx-auto" max-width="520">
    <LoadError v-if="problem === 'error'" @retry="load" />
    <template v-else-if="problem">
      <v-empty-state :icon="mdiLinkVariantOff" :title="$t(`join.${problem}`)" :text="$t('join.askAgain')" data-testid="join-problem" />
    </template>
    <v-progress-linear v-else-if="!preview" indeterminate color="primary" />
    <template v-else>
      <v-card-item :prepend-icon="mdiAccountGroupOutline">
        <v-card-title class="text-wrap" data-testid="join-title">{{ preview.community.title }}</v-card-title>
        <v-card-subtitle>{{ $t('communities.members', preview.community.member_count) }}</v-card-subtitle>
      </v-card-item>
      <v-card-text>
        <p class="mb-2">{{ $t('join.invitedBy', { name: preview.inviter_name }) }}</p>
        <p v-if="preview.community.description" class="text-medium-emphasis mb-2">{{ preview.community.description }}</p>
        <v-alert v-if="preview.community.requires_approval && !status" type="info" variant="tonal" density="compact">{{ $t('join.approvalNote') }}</v-alert>
        <p v-if="preview.backups?.length && !status" class="text-body-small text-medium-emphasis mt-2" data-testid="join-backups">
          {{ $t('join.backups', { servers: preview.backups.join(', ') }) }} <router-link :to="{ name: 'privacy' }">{{ $t('nav.privacy') }}</router-link>
        </p>
        <v-alert v-if="joinedPending || status === 'pending'" type="success" variant="tonal" data-testid="join-pending">{{ $t('join.pending') }}</v-alert>
        <v-alert v-else-if="status === 'suspended'" type="warning" variant="tonal">{{ $t('join.unavailable') }}</v-alert>
      </v-card-text>
      <v-card-actions class="px-4 pb-4">
        <v-btn v-if="status === 'active'" color="primary" variant="flat" block size="large" :to="{ name: 'community', params: { id: preview.community.id } }">
          {{ $t('join.open') }}
        </v-btn>
        <v-btn v-else-if="!status && !joinedPending" color="primary" variant="flat" block size="large" :loading="joining" data-testid="join" @click="join">
          {{ auth.signedIn ? $t('join.join') : $t('join.signInToJoin') }}
        </v-btn>
      </v-card-actions>
    </template>
  </v-card>
</template>
