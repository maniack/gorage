<script setup lang="ts">
defineEmits<{ retry: [] }>()
</script>

<template>
  <v-alert type="error" variant="tonal" data-testid="load-failed">
    {{ $t('errors.generic') }}
    <template #append>
      <v-btn variant="text" data-testid="load-retry" @click="$emit('retry')">{{ $t('errors.retry') }}</v-btn>
    </template>
  </v-alert>
</template>
