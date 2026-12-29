<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Listing } from '../api/types'
import ApproxPrice from '../components/ApproxPrice.vue'
import { categoryIcon } from './catalog'
import FavoriteButton from './FavoriteButton.vue'
import { listingPrice } from './price'
import { trustLine } from '../people'

const props = defineProps<{ listing: Listing }>()
const emit = defineEmits<{ favorite: [boolean] }>()
const { t, locale } = useI18n()
const price = computed(() => listingPrice(props.listing, locale.value, t('price.free')))
</script>

<template>
  <v-card :to="{ name: 'listing', params: { id: listing.id } }" class="h-100 d-flex flex-column" data-testid="listing-card">
    <div class="listing-cover d-flex align-center justify-center">
      <v-img v-if="listing.cover_url" :src="listing.cover_url" cover class="cover-img" alt="" data-testid="listing-cover" />
      <v-icon v-else :icon="categoryIcon(listing.category)" size="48" color="primary" />
      <v-chip v-if="listing.status !== 'active'" size="small" class="status-chip" :color="listing.status === 'reserved' ? 'warning' : undefined" variant="flat">
        {{ $t(`listingState.${listing.status}`) }}
      </v-chip>
      <FavoriteButton v-if="!listing.is_mine" :listing="listing" class="favorite" @changed="(on) => emit('favorite', on)" />
    </div>
    <v-card-item class="pb-1">
      <div class="text-title-medium font-weight-bold" data-testid="listing-price">{{ price }}</div>
      <ApproxPrice class="text-body-medium" :amount="listing.price_amount" :currency="listing.currency" />
      <div class="text-body-medium listing-title" data-testid="listing-title">{{ listing.title }}</div>
    </v-card-item>
    <v-card-text class="pt-0 mt-auto text-body-small text-medium-emphasis">
      {{ $t(`category.${listing.category}`) }} · {{ listing.is_mine ? $t('listings.yours') : trustLine(t, listing.seller) }}
    </v-card-text>
  </v-card>
</template>

<style scoped>
.listing-cover {
  position: relative;
  overflow: hidden;
  aspect-ratio: 4 / 3;
  background: rgba(var(--v-theme-primary), 0.08);
}
.cover-img {
  position: absolute;
  inset: 0;
}
.status-chip {
  position: absolute;
  left: 8px;
  top: 8px;
}
.favorite {
  position: absolute;
  right: 4px;
  top: 4px;
  background: rgba(var(--v-theme-surface), 0.8);
}
.listing-title {
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
</style>
