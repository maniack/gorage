<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { currencyOptions } from '../currencies'

const model = defineModel<string | null>({ required: true })
defineProps<{ label?: string }>()
const { locale, t } = useI18n()

// Popular currencies first, then the rest; typing filters the whole list.
const items = computed(() => {
  const { popular, all } = currencyOptions(locale.value)
  const top = new Set(popular.map((c) => c.code))
  return [...popular, ...all.filter((c) => !top.has(c.code))].map((c) => ({ title: c.label, value: c.code }))
})
</script>

<template>
  <v-autocomplete
    v-model="model"
    :items="items"
    :label="label ?? t('settings.currency')"
    :no-data-text="t('currency.none')"
    hide-details="auto"
    auto-select-first
    data-testid="currency"
  />
</template>
