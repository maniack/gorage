<script setup lang="ts">
import { mdiMapMarkerQuestionOutline } from '@mdi/js'
</script>

<template>
  <v-empty-state :icon="mdiMapMarkerQuestionOutline" :title="$t('notFound.title')">
    <template #actions>
      <v-btn color="primary" variant="tonal" to="/">{{ $t('notFound.back') }}</v-btn>
    </template>
  </v-empty-state>
</template>
