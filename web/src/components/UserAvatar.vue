<script setup lang="ts">
import { mdiAccountOutline } from '@mdi/js'
import { computed } from 'vue'

// name is null when the person's identity is hidden (DESIGN §2): a neutral
// icon, never initials that would hint at who it is.
const props = withDefaults(defineProps<{ name: string | null; url?: string | null; size?: number | string; variant?: 'flat' | 'tonal' }>(), {
  url: null,
  size: 40,
  variant: 'tonal',
})
const initials = computed(() =>
  (props.name ?? '')
    .split(/\s+/)
    .filter(Boolean)
    .map((w) => w[0])
    .join('')
    .slice(0, 2)
    .toUpperCase(),
)
</script>

<template>
  <v-avatar :size="size" color="primary" :variant="variant">
    <v-img v-if="url" :src="url" alt="" />
    <span v-else-if="initials" class="font-weight-bold">{{ initials }}</span>
    <v-icon v-else :icon="mdiAccountOutline" data-testid="anonymous-avatar" />
  </v-avatar>
</template>
