<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useAuthStore } from '../stores/auth'
import { backupsApi, type Moved, type Uncopied } from './api'

// Another server leads the community: here it can only be read. What the
// viewer changed after the last copy is listed, to be repeated there.
const props = defineProps<{ communityId: number }>()
const api = backupsApi(useAuthStore().api)
const moved = ref<Moved | null>(null)

async function load() {
  moved.value = await api.moved(props.communityId).catch(() => null)
}
onMounted(load)
watch(() => props.communityId, load)

const target = (u: Uncopied) =>
  u.kind === 'listing'
    ? { name: 'listing', params: { id: u.id } }
    : u.kind === 'deal'
      ? { name: 'deal', params: { id: u.id } }
      : { name: 'conversation', params: { id: u.id } }
</script>

<template>
  <v-alert v-if="moved?.server" type="warning" variant="tonal" class="mb-4" data-testid="moved">
    <p>{{ $t('moved.text') }} <a :href="moved.server.url">{{ moved.server.name }}</a></p>
    <template v-if="moved.uncopied?.length">
      <p class="mt-2 font-weight-medium">{{ $t('moved.uncopied') }}</p>
      <ul class="ml-4">
        <li v-for="u in moved.uncopied" :key="u.kind + u.id" data-testid="uncopied">
          <template v-if="u.kind === 'ownership'">{{ $t('moved.ownership') }}</template>
          <router-link v-else :to="target(u)">{{ $t(`moved.${u.kind}`, { title: u.title, n: u.count }) }}</router-link>
        </li>
      </ul>
    </template>
  </v-alert>
</template>
