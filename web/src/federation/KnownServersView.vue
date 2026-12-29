<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { backupsApi, type KnownServer } from './api'
import IntroduceSwitch from './IntroduceSwitch.vue'
import LoadError from '../components/LoadError.vue'

// Where other servers are now. If a community's own server is gone, its
// backup can be found here, even after it has moved.
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = backupsApi(auth.api)

const servers = ref<KnownServer[] | null>(null)
const failed = ref(false)

async function load() {
  failed.value = false
  try {
    servers.value = await api.servers()
  } catch {
    failed.value = true
  }
}
onMounted(load)

async function block(s: KnownServer) {
  if (!s.key) return
  try {
    await (s.blocked ? api.unblock(s.key) : api.block(s.key))
    await load()
  } catch (e) {
    ui.notify(t(e instanceof ApiError && e.status === 409 ? 'servers.disconnectFirst' : 'errors.generic'), 'error')
  }
}
</script>

<template>
  <h1 class="text-headline-small mb-2">{{ $t('servers.title') }}</h1>
  <p class="text-body-medium mb-4">{{ $t('servers.about') }}</p>
  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!servers" indeterminate color="primary" />
  <template v-else>
    <v-card v-if="auth.me?.is_admin" class="mb-4"><v-card-text><IntroduceSwitch /></v-card-text></v-card>
    <v-empty-state v-if="!servers.length" :title="$t('servers.empty')" />
    <v-card v-else>
      <v-list lines="three">
        <v-list-item v-for="s in servers" :key="s.url" :title="s.name" data-testid="known-server">
          <v-list-item-subtitle><a :href="s.url" target="_blank" rel="noopener noreferrer">{{ s.url }}</a></v-list-item-subtitle>
          <v-list-item-subtitle v-if="s.former.length">{{ $t('servers.former', { urls: s.former.join(', ') }) }}</v-list-item-subtitle>
          <v-list-item-subtitle>
            {{ $t('servers.seen', { date: formatDate(s.last_seen_at, locale) }) }}
            <template v-if="s.introduced_by"> · {{ $t('servers.by', { name: s.introduced_by }) }}</template>
            <template v-if="s.private"> · {{ $t('servers.private') }}</template>
          </v-list-item-subtitle>
          <template v-if="s.key && !s.linked" #append>
            <v-btn variant="text" size="small" :color="s.blocked ? undefined : 'error'" data-testid="server-block" @click="block(s)">{{ $t(s.blocked ? 'servers.unblock' : 'servers.block') }}</v-btn>
          </template>
        </v-list-item>
      </v-list>
    </v-card>
  </template>
</template>
