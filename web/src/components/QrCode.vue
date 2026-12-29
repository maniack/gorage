<script setup lang="ts">
import { encode } from 'uqr'
import { computed } from 'vue'

// Always dark on white, with a margin: many cameras cannot read the reverse.
const props = defineProps<{ text: string; label: string }>()
const qr = computed(() => encode(props.text, { ecc: 'M', border: 3 }))
const path = computed(() => qr.value.data.flatMap((row, y) => row.flatMap((dark, x) => (dark ? [`M${x},${y}h1v1h-1z`] : []))).join(''))
</script>

<template>
  <svg :viewBox="`0 0 ${qr.size} ${qr.size}`" class="qr" role="img" :aria-label="label" shape-rendering="crispEdges">
    <rect width="100%" height="100%" fill="#fff" />
    <path :d="path" fill="#000" />
  </svg>
</template>

<style scoped>
.qr {
  width: 100%;
  max-width: 240px;
  display: block;
  border-radius: 8px;
}
</style>
