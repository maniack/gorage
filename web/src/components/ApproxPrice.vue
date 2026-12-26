<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatApprox } from '../listings/price'
import { useRatesStore } from '../stores/rates'

// "≈ 16 500 ₽" next to a price in another currency; nothing when the
// currency is the user's own or there is no fresh rate.
const props = defineProps<{ amount: string | null | undefined; currency: string | null | undefined }>()
const { locale } = useI18n()
const rates = useRatesStore()
const text = computed(() => {
  const c = rates.convert(props.amount, props.currency)
  return c ? formatApprox(c.amount, c.currency, locale.value) : ''
})
</script>

<template>
  <span v-if="text" class="text-medium-emphasis font-weight-regular text-no-wrap" data-testid="approx-price">{{ text }}</span>
</template>
