<script setup lang="ts">
import { mdiHeartOutline } from '@mdi/js'
import ListingGrid from './ListingGrid.vue'

const query = { favorites: 'true' }
</script>

<template>
  <h1 class="text-headline-small mb-4">{{ $t('nav.favorites') }}</h1>
  <ListingGrid :query="query">
    <template #empty>
      <v-empty-state :icon="mdiHeartOutline" :title="$t('listings.noFavorites')" :text="$t('listings.noFavoritesHint')" />
    </template>
  </ListingGrid>
</template>
