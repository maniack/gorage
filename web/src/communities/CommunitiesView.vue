<script setup lang="ts">
import { mdiAccountGroupOutline, mdiPlus } from '@mdi/js'
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import type { Community } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { backupsApi, type Kept } from '../federation/api'
import { useConfigStore } from '../stores/config'
import { communitiesApi } from './api'
import CreateCommunityDialog from './CreateCommunityDialog.vue'
import LoadError from '../components/LoadError.vue'

const auth = useAuthStore()
const router = useRouter()
const api = communitiesApi(auth.api)
const list = ref<Community[] | null>(null)
const failed = ref(false)
const creating = ref(false)

// Communities whose copies this server keeps: after a disaster people come here
// looking for them.
const kept = ref<Kept[]>([])
const cfg = useConfigStore()
onMounted(async () => {
  try {
    if ((await cfg.load())?.federation) kept.value = await backupsApi(auth.api).kept()
  } catch {
    // The rest of the page does not depend on it.
  }
})

async function load() {
  failed.value = false
  try {
    list.value = await api.list()
  } catch {
    failed.value = true
  }
}
onMounted(load)

function created(c: Community) {
  void router.push({ name: 'community', params: { id: c.id } })
}
</script>

<template>
  <div class="d-flex flex-wrap align-center ga-2 mb-4">
    <h1 class="text-headline-small">{{ $t('nav.communities') }}</h1>
    <v-spacer />
    <v-btn v-if="auth.me?.is_admin" color="primary" variant="flat" :prepend-icon="mdiPlus" data-testid="new-community" @click="creating = true">
      {{ $t('communities.new') }}
    </v-btn>
  </div>

  <v-alert v-if="kept.length" type="info" variant="tonal" class="mb-4" data-testid="kept-link">
    {{ $t('kept.link', { names: kept.map((k) => k.community).join(', ') }) }} <router-link :to="{ name: 'kept' }">{{ $t('kept.open') }}</router-link>
  </v-alert>

  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="list === null" indeterminate color="primary" />
  <v-empty-state v-else-if="list.length === 0" :icon="mdiAccountGroupOutline" :title="$t('communities.emptyTitle')" :text="$t('communities.empty')" />

  <v-row v-else>
    <v-col v-for="c in list" :key="c.id" cols="12" sm="6">
      <v-card :to="{ name: 'community', params: { id: c.id } }" class="h-100" data-testid="community-card">
        <v-card-item>
          <v-card-title class="text-wrap">{{ c.title }}</v-card-title>
          <v-card-subtitle>{{ $t('communities.members', c.member_count) }}</v-card-subtitle>
          <template #append>
            <v-chip v-if="c.moved" size="small" variant="tonal">{{ $t('moved.chip') }}</v-chip>
            <v-chip v-else-if="c.membership?.status === 'pending'" size="small" color="warning" variant="tonal">{{ $t('status.pending') }}</v-chip>
            <v-chip v-else-if="c.membership && c.membership.role !== 'member'" size="small" color="primary" variant="tonal">
              {{ $t(`role.${c.membership.role}`) }}
            </v-chip>
          </template>
        </v-card-item>
        <v-card-text v-if="c.description" class="text-medium-emphasis">{{ c.description }}</v-card-text>
      </v-card>
    </v-col>
  </v-row>

  <p v-if="cfg.config?.federation" class="mt-6 text-body-medium"><router-link :to="{ name: 'servers' }" data-testid="servers-link">{{ $t('servers.title') }}</router-link></p>

  <CreateCommunityDialog v-model="creating" @created="created" />
</template>
