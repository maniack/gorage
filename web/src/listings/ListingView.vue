<script setup lang="ts">
import { mdiAccountGroupOutline, mdiCameraOutline, mdiDotsVertical, mdiEarth, mdiFlagOutline, mdiLockOutline, mdiPencilOutline } from '@mdi/js'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Listing } from '../api/types'
import ApproxPrice from '../components/ApproxPrice.vue'
import ExperiencedBadge from '../components/ExperiencedBadge.vue'
import TrustChips from '../components/TrustChips.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import { listingsApi } from './api'
import { categoryIcon } from './catalog'
import ContactSeller from '../conversations/ContactSeller.vue'
import { dealsApi } from '../deals/api'
import ReportDialog from '../moderation/ReportDialog.vue'
import FavoriteButton from './FavoriteButton.vue'
import { listingPrice } from './price'
import DeleteListing from './DeleteListing.vue'
import PriceHistory from './PriceHistory.vue'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ id: string }>()
const { t, locale } = useI18n()
const api = listingsApi(useAuthStore().api)

const listing = ref<Listing | null>(null)
const current = ref(0)
const missing = ref(false)
const failed = ref(false)

async function load() {
  missing.value = failed.value = false
  try {
    listing.value = await api.get(Number(props.id))
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else failed.value = true
  }
}
onMounted(load)
watch(() => props.id, load)

const reporting = ref(false)
const waiting = ref(false)
async function toggleWaitlist() {
  if (!listing.value) return
  waiting.value = true
  try {
    await dealsApi(useAuthStore().api).waitlist(listing.value.id, !listing.value.waitlisted)
    listing.value.waitlisted = !listing.value.waitlisted
  } finally {
    waiting.value = false
  }
}

const price = computed(() => (listing.value ? listingPrice(listing.value, locale.value, t('price.free')) : ''))
</script>

<template>
  <v-empty-state v-if="missing" :title="$t('listings.notFound')" :text="$t('listings.notFoundHint')" data-testid="listing-missing">
    <template #actions>
      <v-btn variant="tonal" color="primary" to="/">{{ $t('notFound.back') }}</v-btn>
    </template>
  </v-empty-state>
  <LoadError v-else-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!listing" indeterminate color="primary" />

  <v-row v-else>
    <ReportDialog v-model="reporting" target-type="listing" :target-id="listing.id" :communities="listing.communities" />
    <v-col cols="12" md="7">
      <template v-if="listing.photos?.length">
        <v-sheet rounded="lg" class="cover overflow-hidden">
          <v-carousel v-model="current" height="100%" hide-delimiters :show-arrows="listing.photos.length > 1 ? 'hover' : false" data-testid="gallery">
            <v-carousel-item v-for="p in listing.photos" :key="p.id" :src="p.full_url" :aspect-ratio="p.width / p.height" contain />
          </v-carousel>
        </v-sheet>
        <div v-if="listing.photos.length > 1" class="d-flex ga-2 mt-2 overflow-x-auto" data-testid="gallery-thumbs">
          <button v-for="(p, i) in listing.photos" :key="p.id" type="button" class="thumb" :class="{ active: i === current }" @click="current = i">
            <v-img :src="p.thumb_url" cover width="64" height="64" class="rounded" />
          </button>
        </div>
      </template>
      <v-sheet v-else rounded="lg" class="cover d-flex align-center justify-center">
        <v-icon :icon="categoryIcon(listing.category)" size="96" color="primary" />
      </v-sheet>
      <v-tooltip v-if="listing.own_photos" :text="$t('trust.ownPhotosHint')" location="bottom">
        <template #activator="{ props: tip }">
          <v-chip v-bind="tip" class="mt-2" size="small" color="success" variant="tonal" :prepend-icon="mdiCameraOutline" data-testid="own-photos">{{ $t('trust.ownPhotos') }}</v-chip>
        </template>
      </v-tooltip>
      <div v-if="listing.description" class="mt-4 text-body-large description" data-testid="listing-description">{{ listing.description }}</div>
    </v-col>
    <v-col cols="12" md="5">
      <v-card>
        <v-card-item>
          <div class="d-flex align-start">
            <div class="flex-grow-1 title">
              <v-chip v-if="listing.status !== 'active'" size="small" class="mb-2" :color="listing.status === 'reserved' ? 'warning' : undefined">
                {{ $t(`listingState.${listing.status}`) }}
              </v-chip>
              <h1 class="text-headline-small" data-testid="listing-title">{{ listing.title }}</h1>
              <div class="text-headline-small font-weight-bold mt-1" data-testid="listing-price">{{ price }}</div>
              <ApproxPrice :amount="listing.price_amount" :currency="listing.currency" />
              <div v-if="listing.price_type === 'negotiable'" class="text-body-medium text-medium-emphasis">{{ $t('priceType.negotiable') }}</div>
            </div>
            <FavoriteButton v-if="!listing.is_mine" :listing="listing" size="default" @changed="(on) => (listing!.favorite = on)" />
            <v-menu v-if="!listing.is_mine" location="bottom end">
              <template #activator="{ props: menu }">
                <v-btn v-bind="menu" :icon="mdiDotsVertical" variant="text" :aria-label="$t('report.more')" data-testid="listing-more" />
              </template>
              <v-list density="compact">
                <v-list-item :prepend-icon="mdiFlagOutline" :title="$t('report.listingTitle')" data-testid="report-listing" @click="reporting = true" />
              </v-list>
            </v-menu>
          </div>
        </v-card-item>
        <v-card-text v-if="listing.price_history?.length" class="pt-2"><PriceHistory :listing="listing" /></v-card-text>
        <v-card-text class="pt-2">
        <dl class="facts" data-testid="listing-facts">
          <div>
            <dt class="text-body-small text-medium-emphasis">{{ $t('listings.category') }}</dt>
            <dd>{{ $t(`category.${listing.category}`) }}</dd>
          </div>
          <div>
            <dt class="text-body-small text-medium-emphasis">{{ $t('listings.condition') }}</dt>
            <dd>{{ $t(`condition.${listing.condition}`) }}</dd>
          </div>
          <div>
            <dt class="text-body-small text-medium-emphasis">{{ $t('listings.visibleTo') }}</dt>
            <dd><v-icon :icon="listing.visibility === 'instance' ? mdiEarth : mdiAccountGroupOutline" size="18" class="mr-1" />{{ listing.visibility === 'instance' ? $t('visibility.instance') : (listing.communities ?? []).map((c) => c.title).join(', ') }}</dd>
          </div>
          <div>
            <dt class="text-body-small text-medium-emphasis">{{ $t('listings.published') }}</dt>
            <dd>{{ formatDate(listing.bumped_at, locale) }}</dd>
          </div>
        </dl>
        </v-card-text>
        <v-divider />
        <v-list-item class="seller py-3" :to="{ name: 'profile', params: { id: listing.seller.id } }" data-testid="listing-seller">
          <template #prepend><UserAvatar :name="listing.seller.display_name" :url="listing.seller.avatar_url" /></template>
          <v-list-item-title>{{ listing.seller.display_name ?? $t('person.seller') }}</v-list-item-title>
          <v-list-item-subtitle v-if="listing.is_mine || listing.seller.display_name">{{ listing.is_mine ? $t('listings.yours') : $t('listings.seller') }}</v-list-item-subtitle>
          <ExperiencedBadge v-if="listing.seller.trust?.experienced" class="mt-1" />
          <TrustChips v-if="!listing.is_mine && listing.seller.trust" :trust="listing.seller.trust" listings vouching class="mt-1" />
          <div v-if="!listing.is_mine && !listing.seller.display_name" class="text-body-small text-medium-emphasis mt-1" data-testid="identity-hidden">{{ $t('trust.hiddenHint') }}</div>
        </v-list-item>
        <v-card-actions v-if="listing.is_mine && (listing.status === 'draft' || listing.status === 'active')" class="px-4 pb-4">
          <v-btn color="primary" variant="flat" block :prepend-icon="mdiPencilOutline" :to="{ name: 'listing-edit', params: { id: listing.id } }" data-testid="edit-listing">
            {{ $t('listings.edit') }}
          </v-btn>
        </v-card-actions>
        <v-card-text v-if="listing.is_mine && (listing.status === 'reserved' || listing.status === 'sold')" class="text-body-small text-medium-emphasis d-flex" data-testid="listing-locked">
          <v-icon :icon="mdiLockOutline" size="16" class="mr-1" />{{ $t(listing.status === 'sold' ? 'listings.lockedSold' : 'listings.lockedReserved') }}
        </v-card-text>
        <v-card-text v-if="listing.deal_id" class="pt-0">
          <v-btn block color="primary" variant="tonal" :to="{ name: 'deal', params: { id: listing.deal_id } }" data-testid="listing-deal">{{ $t('deal.open') }}</v-btn>
        </v-card-text>
        <v-card-text v-else-if="!listing.is_mine && listing.status === 'reserved'">
          <p class="text-body-medium mb-2">{{ $t('deal.reservedNote') }}</p>
          <v-btn block :variant="listing.waitlisted ? 'tonal' : 'flat'" color="primary" :loading="waiting" data-testid="waitlist" @click="toggleWaitlist">
            {{ listing.waitlisted ? $t('deal.leaveWaitlist') : $t('deal.joinWaitlist') }}
          </v-btn>
          <ContactSeller v-if="listing.conversation_id" :listing="listing" class="mt-2" />
        </v-card-text>
        <v-card-text v-else-if="!listing.is_mine && (listing.status === 'active' || listing.conversation_id)">
          <ContactSeller :listing="listing" />
        </v-card-text>
        <v-card-text v-if="listing.is_mine && listing.status !== 'reserved'" class="pt-0"><DeleteListing :listing="listing" /></v-card-text>
      </v-card>
    </v-col>
  </v-row>
</template>

<style scoped>
.cover {
  aspect-ratio: 4 / 3;
  background: rgba(var(--v-theme-primary), 0.08);
}
.thumb {
  padding: 0;
  border: 0;
  background: none;
  border-radius: 6px;
  outline: 3px solid transparent;
  outline-offset: -3px;
  flex: none;
}
.thumb.active {
  outline-color: rgb(var(--v-theme-primary));
}
.seller :deep(.v-list-item__prepend) {
  align-self: start;
}
.title {
  min-width: 0;
  overflow-wrap: break-word;
}
.description {
  white-space: pre-line;
}
</style>
