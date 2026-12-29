<script setup lang="ts">
import { useRatesStore } from '../stores/rates'

// The link and its wording are a condition of the free rates API.
const rates = useRatesStore()
</script>

<template>
  <a
    v-if="rates.available"
    href="https://www.exchangerate-api.com"
    target="_blank"
    rel="noopener"
    class="text-medium-emphasis"
    :title="$t('fx.approximate')"
    data-testid="fx-attribution"
    >Rates By Exchange Rate API</a
  >
</template>
