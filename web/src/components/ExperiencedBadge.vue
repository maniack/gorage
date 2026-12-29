<script setup lang="ts">
import { mdiMedalOutline } from '@mdi/js'
</script>

<template>
  <v-tooltip :text="$t('trust.experiencedHint')" location="bottom" open-on-click>
    <template #activator="{ props: tip }">
      <v-chip v-bind="tip" size="small" color="success" variant="tonal" :prepend-icon="mdiMedalOutline" data-testid="experienced">{{ $t('trust.experienced') }}</v-chip>
    </template>
  </v-tooltip>
</template>
