<script setup lang="ts">
import { mdiFilterVariant, mdiMagnify, mdiPackageVariantClosed } from '@mdi/js'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import type { Community } from '../api/types'
import { communitiesApi } from '../communities/api'
import { useAuthStore } from '../stores/auth'
import type { FeedQuery } from './api'
import { CATEGORIES } from './catalog'
import ListingGrid from './ListingGrid.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const communities = ref<Community[]>([])
onMounted(async () => {
  try {
    communities.value = (await communitiesApi(auth.api).list()).filter((c) => c.membership?.status === 'active')
  } catch {
    communities.value = []
  }
})

// Filters live in the URL: shareable, and kept by the back button.
const FILTERS = ['q', 'community', 'category', 'price_type', 'min', 'max'] as const
const query = computed<FeedQuery>(() => {
  const out: FeedQuery = {}
  for (const k of FILTERS) {
    const v = route.query[k]
    if (typeof v === 'string' && v) out[k] = v
  }
  return out
})
function setFilter(key: (typeof FILTERS)[number], value: string | null | undefined) {
  void router.replace({ query: { ...route.query, [key]: value || undefined } })
}

const categoryItems = computed(() => CATEGORIES.map((c) => ({ value: c, title: t(`category.${c}`) })))
const priceItems = computed(() => (['fixed', 'negotiable', 'free'] as const).map((p) => ({ value: p, title: t(`priceType.${p}`) })))
const filtersOpen = ref(false)
const activeFilters = computed(() => ['category', 'price_type', 'min', 'max'].filter((k) => query.value[k]).length)

const decimalRule = (v: string) => !v || /^\d+(\.\d+)?$/.test(v) || t('listings.numberHint')
function setAmount(key: 'min' | 'max', v: string) {
  if (decimalRule(v) === true) setFilter(key, v)
}
</script>

<template>
  <div class="d-flex align-center flex-wrap ga-2 mb-3">
    <v-chip-group :model-value="query.community ?? ''" mandatory selected-class="text-primary" class="flex-grow-1" data-testid="community-filter"
      @update:model-value="(v: string) => setFilter('community', v)">
      <v-chip value="" filter variant="outlined">{{ $t('listings.allCommunities') }}</v-chip>
      <v-chip v-for="c in communities" :key="c.id" :value="String(c.id)" filter variant="outlined">{{ c.title }}</v-chip>
    </v-chip-group>
    <v-btn :prepend-icon="mdiFilterVariant" variant="tonal" data-testid="filters-toggle" @click="filtersOpen = !filtersOpen">
      {{ $t('listings.filters') }}<template v-if="activeFilters"> · {{ activeFilters }}</template>
    </v-btn>
  </div>

  <v-expand-transition>
    <v-card v-show="filtersOpen" class="mb-4" data-testid="filters">
      <v-card-text>
        <v-row dense>
          <v-col cols="12" sm="6" md="3">
            <v-select :model-value="query.category ?? null" :items="categoryItems" :label="$t('listings.category')" clearable hide-details
              variant="outlined" density="comfortable" data-testid="filter-category" @update:model-value="(v) => setFilter('category', v)" />
          </v-col>
          <v-col cols="12" sm="6" md="3">
            <v-select :model-value="query.price_type ?? null" :items="priceItems" :label="$t('listings.priceType')" clearable hide-details
              variant="outlined" density="comfortable" data-testid="filter-price-type" @update:model-value="(v) => setFilter('price_type', v)" />
          </v-col>
          <v-col cols="6" md="3">
            <v-text-field :model-value="query.min ?? ''" :label="$t('listings.min')" :suffix="auth.me?.preferred_currency ?? undefined" :rules="[decimalRule]" inputmode="decimal" hide-details="auto"
              clearable @update:model-value="(v) => setAmount('min', v ?? '')" />
          </v-col>
          <v-col cols="6" md="3">
            <v-text-field :model-value="query.max ?? ''" :label="$t('listings.max')" :suffix="auth.me?.preferred_currency ?? undefined" :rules="[decimalRule]" inputmode="decimal" hide-details="auto"
              clearable @update:model-value="(v) => setAmount('max', v ?? '')" />
          </v-col>
        </v-row>
        <div class="text-body-small text-medium-emphasis mt-2">{{ $t('listings.rangeHint') }}</div>
      </v-card-text>
    </v-card>
  </v-expand-transition>

  <div v-if="query.q" class="text-title-large mb-3" data-testid="search-title">{{ $t('home.searchTitle', { q: query.q }) }}</div>

  <ListingGrid :query="query">
    <template #empty>
      <v-empty-state v-if="query.q || activeFilters" :icon="mdiMagnify" :title="$t('listings.noResults')" :text="$t('listings.noResultsHint')" data-testid="feed-empty" />
      <v-empty-state v-else :icon="mdiPackageVariantClosed" :title="$t('home.emptyTitle')" :text="$t('home.empty')" data-testid="feed-empty">
        <template #actions>
          <v-btn color="primary" variant="flat" :to="{ name: 'listing-new' }">{{ $t('listings.post') }}</v-btn>
        </template>
      </v-empty-state>
    </template>
  </ListingGrid>
</template>
