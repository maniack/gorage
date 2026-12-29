<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Listing } from '../api/types'
import { formatDate } from '../format'
import { listingPrice } from './price'
import { change, priceSteps, shownSince, type PriceStep } from './priceSteps'

const props = defineProps<{ listing: Listing }>()
const { t, locale } = useI18n()

const steps = computed(() => priceSteps(props.listing))
const percent = computed(() => change(steps.value, locale.value))
const path = computed(() => steps.value.map((s, i) => `${i ? 'V' : 'M0,'}${s.y * 100} H${s.x1 * 100}`).join(' '))
const highest = computed(() => steps.value.reduce((a, b) => (b.value > a.value ? b : a)))
const lowest = computed(() => steps.value.reduce((a, b) => (b.value < a.value ? b : a)))
const open = computed(() => props.listing.status === 'active' || props.listing.status === 'reserved')
const picked = ref<number | null>(null)
const shown = computed(() => (picked.value === null ? null : (steps.value[picked.value] ?? null)))

const price = (p: Pick<Listing, 'price_type' | 'price_amount' | 'currency'>) => listingPrice(p, locale.value, t('price.free'))
const period = (s: PriceStep) =>
  s.to ? `${formatDate(s.from, locale.value)} – ${formatDate(s.to, locale.value)}` : t('listings.priceSince', { date: formatDate(s.from, locale.value) })

function point(e: PointerEvent) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const x = box.width ? (e.clientX - box.left) / box.width : 0
  const i = steps.value.findIndex((s) => x < s.x1)
  picked.value = i < 0 ? steps.value.length - 1 : i
}
function move(by: number) {
  const last = steps.value.length - 1
  picked.value = Math.min(last, Math.max(0, (picked.value ?? last) + by))
}
</script>

<template>
  <div class="text-body-medium" data-testid="price-history">
    <template v-if="steps.length">
      <div class="d-flex flex-wrap justify-space-between ga-2 mb-2" aria-live="polite">
        <span class="text-medium-emphasis">{{ $t('listings.priceHistory') }}</span>
        <span v-if="shown" data-testid="price-readout"><b>{{ price(shown) }}</b> <span class="text-medium-emphasis">{{ period(shown) }}</span></span>
        <span v-else-if="percent" class="text-medium-emphasis" data-testid="price-change">{{ $t('listings.priceChange', { percent }) }}</span>
      </div>
      <div class="d-flex">
        <div
          class="plot flex-grow-1"
          tabindex="0"
          role="group"
          :aria-label="$t('listings.priceChart')"
          data-testid="price-chart"
          @pointermove="point"
          @pointerdown="point"
          @pointerleave="picked = null"
          @focus="picked ??= steps.length - 1"
          @blur="picked = null"
          @keydown.left.prevent="move(-1)"
          @keydown.right.prevent="move(1)"
        >
          <div class="grid" style="top: 0" />
          <div class="grid" style="top: 100%" />
          <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
            <path :d="path" class="line" />
            <path v-if="shown" :d="`M${shown.x0 * 100},${shown.y * 100} H${shown.x1 * 100}`" class="line picked" />
          </svg>
          <div v-if="shown" class="cross" :style="{ left: `${shown.x0 * 100}%` }" />
          <div class="dot" :style="{ left: `${(shown ? shown.x0 : 1) * 100}%`, top: `${(shown ?? steps.at(-1)!).y * 100}%` }" />
        </div>
        <div class="scale text-body-small text-medium-emphasis d-flex flex-column justify-space-between">
          <span>{{ price(highest) }}</span>
          <span>{{ price(lowest) }}</span>
        </div>
      </div>
      <div class="d-flex justify-space-between text-body-small text-medium-emphasis" data-testid="price-dates">
        <span>{{ formatDate(shownSince(listing), locale) }}</span>
        <span>{{ open ? $t('listings.today') : formatDate(listing.updated_at, locale) }}</span>
      </div>
    </template>
    <details class="mt-2" :open="!steps.length">
      <summary class="text-medium-emphasis">{{ $t('listings.earlierPrices') }}</summary>
      <div v-for="h in [...(listing.price_history ?? [])].reverse()" :key="h.replaced_at" data-testid="past-price">
        {{ $t('listings.priceUntil', { price: price(h), date: formatDate(h.replaced_at, locale) }) }}
      </div>
    </details>
  </div>
</template>

<style scoped>
.plot {
  position: relative;
  height: 96px;
  margin: 8px 6px;
  cursor: crosshair;
  touch-action: pan-y;
}
.plot svg {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  overflow: visible;
}
.line {
  fill: none;
  stroke: rgb(var(--v-theme-primary));
  stroke-width: 2px;
  stroke-linejoin: round;
  stroke-linecap: round;
  vector-effect: non-scaling-stroke;
}
.picked {
  stroke-width: 4px;
}
.grid {
  position: absolute;
  inset-inline: 0;
  border-top: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
}
.cross {
  position: absolute;
  inset-block: 0;
  border-left: 1px solid rgba(var(--v-theme-on-surface), 0.4);
}
.dot {
  position: absolute;
  width: 12px;
  height: 12px;
  margin: -6px;
  border: 2px solid rgb(var(--v-theme-surface));
  border-radius: 50%;
  background: rgb(var(--v-theme-primary));
}
.scale {
  flex: none;
  white-space: nowrap;
  padding-left: 6px;
}
summary {
  cursor: pointer;
}
</style>
