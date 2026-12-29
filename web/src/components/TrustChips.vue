<script setup lang="ts">
import { mdiAccountMultipleOutline, mdiCalendarOutline, mdiCloseCircleOutline, mdiQrcode, mdiShieldCheckOutline, mdiSproutOutline, mdiThumbUpOutline } from '@mdi/js'
import { useI18n } from 'vue-i18n'
import type { Trust } from '../api/types'
import { formatDate } from '../format'

// The trust card shown instead of a hidden identity: deals, listings,
// rating, the newcomer mark and, with `vouching`, who vouched for the person
// and how the people they brought in behave — as numbers, never names
// (DESIGN §2).
defineProps<{ trust: Trust; listings?: boolean; vouching?: boolean }>()
const { locale } = useI18n()
</script>

<template>
  <div data-testid="trust">
    <div class="d-flex flex-wrap ga-1">
      <v-chip v-if="trust.newcomer" size="x-small" color="warning" variant="tonal" :prepend-icon="mdiSproutOutline" data-testid="trust-newcomer">
        {{ $t('trust.newcomer') }}
      </v-chip>
      <v-chip v-if="trust.deals === 0" size="x-small" color="warning" variant="tonal" data-testid="trust-no-deals">{{ $t('trust.noDeals') }}</v-chip>
      <v-chip v-else size="x-small" variant="tonal" data-testid="trust-deals">{{ $t('trust.deals', trust.deals) }}</v-chip>
      <v-chip v-if="vouching && trust.met_deals" size="x-small" color="success" variant="tonal" :prepend-icon="mdiQrcode" data-testid="trust-met">{{ $t('trust.metDeals', { n: trust.met_deals }) }}</v-chip>
      <v-chip v-if="vouching && trust.auto_deals" size="x-small" variant="tonal" data-testid="trust-auto">{{ $t('trust.autoDeals', { n: trust.auto_deals }) }}</v-chip>
      <v-chip v-if="trust.rating !== null" size="x-small" variant="tonal" :prepend-icon="mdiThumbUpOutline" data-testid="trust-rating">
        {{ $t('trust.rating', { rating: trust.rating, n: trust.positive + trust.negative }) }}
      </v-chip>
      <v-chip v-if="listings" size="x-small" variant="tonal">{{ $t('trust.listings', trust.listings) }}</v-chip>
    </div>
    <template v-if="vouching">
      <div v-if="trust.tenure" class="text-body-small mt-1 d-flex align-center" data-testid="trust-tenure">
        <v-icon :icon="mdiCalendarOutline" size="14" class="mr-1" />
        <span>{{ $t('trust.tenure', { community: trust.tenure.community, date: formatDate(trust.tenure.since, locale) }) }}</span>
      </div>
      <div v-if="trust.cancelled" class="text-body-small mt-1 d-flex align-center" data-testid="trust-cancelled">
        <v-icon :icon="mdiCloseCircleOutline" size="14" class="mr-1" />
        <span :class="trust.cancelled * 3 > trust.reservations ? 'text-error' : ''">{{ $t('trust.cancellations', { n: trust.cancelled, total: trust.reservations }) }}</span>
      </div>
      <div v-if="trust.voucher" class="text-body-small mt-1 d-flex align-center" data-testid="trust-voucher">
        <v-icon :icon="mdiShieldCheckOutline" size="14" class="mr-1" />
        <span>
          {{ $t('trust.voucher', { deals: trust.voucher.deals ? $t('trust.dealsShort', trust.voucher.deals) : $t('trust.noDealsShort') }) }}<template
            v-if="trust.voucher.rating !== null"
            >, {{ $t('trust.voucherRating', { rating: trust.voucher.rating }) }}</template
          >
        </span>
      </div>
      <div v-if="trust.invitees.count" class="text-body-small mt-1 d-flex align-center" data-testid="trust-invitees">
        <v-icon :icon="mdiAccountMultipleOutline" size="14" class="mr-1" />
        <span>
          {{ $t('trust.invites', { n: $t('trust.inviteesPeople', trust.invitees.count) }) }}, {{ $t('trust.inviteesDeals', { n: trust.invitees.deals }) }},
          <span :class="trust.invitees.violations ? 'text-error font-weight-medium' : ''">{{
            trust.invitees.violations ? $t('trust.violations', trust.invitees.violations) : $t('trust.noViolations')
          }}</span>
        </span>
      </div>
    </template>
  </div>
</template>
