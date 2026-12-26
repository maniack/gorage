<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { InvitePolicy } from '../api/types'

const model = defineModel<InvitePolicy>({ required: true })
const { t } = useI18n()
const items = computed(() =>
  (['members', 'moderators', 'approval'] as const).map((p) => ({ value: p, title: t(`policy.${p}.title`), subtitle: t(`policy.${p}.text`) })),
)
</script>

<template>
  <v-select v-model="model" :items="items" :label="$t('communities.policy')" variant="outlined" density="comfortable" hide-details data-testid="policy">
    <template #item="{ props, item }">
      <v-list-item v-bind="props" :subtitle="item.subtitle" />
    </template>
  </v-select>
</template>
