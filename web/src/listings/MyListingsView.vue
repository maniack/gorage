<script setup lang="ts">
import { mdiPackageVariantClosed, mdiPlus } from '@mdi/js'
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ListingGrid from './ListingGrid.vue'

const route = useRoute()
const router = useRouter()
const TABS = ['active', 'draft', 'reserved', 'sold', 'archived'] as const
const tab = computed({
  get: () => (TABS as readonly string[]).includes(route.query.status as string) ? (route.query.status as string) : 'active',
  set: (v) => void router.replace({ query: { status: v === 'active' ? undefined : v } }),
})
// Active also covers hidden: the seller should notice a moderator's action.
const query = computed(() => ({ mine: 'true', status: tab.value === 'active' ? 'active,hidden' : tab.value }))
</script>

<template>
  <div class="d-flex align-center mb-2">
    <h1 class="text-h5">{{ $t('nav.mine') }}</h1>
    <v-spacer />
    <v-btn color="primary" variant="flat" :prepend-icon="mdiPlus" :to="{ name: 'listing-new' }">{{ $t('listings.post') }}</v-btn>
  </div>
  <v-tabs v-model="tab" color="primary" class="mb-4" show-arrows data-testid="my-tabs">
    <v-tab v-for="s in TABS" :key="s" :value="s">{{ $t(`listingStatus.${s}`) }}</v-tab>
  </v-tabs>
  <ListingGrid :query="query">
    <template #empty>
      <v-empty-state :icon="mdiPackageVariantClosed" :title="$t('listings.noneInTab')" />
    </template>
  </ListingGrid>
</template>
