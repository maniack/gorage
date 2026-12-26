<script setup lang="ts">
import { mdiContentCopy } from '@mdi/js'
import { useI18n } from 'vue-i18n'
import { useUiStore } from '../stores/ui'

const props = defineProps<{ label: string; value: string }>()
const { t } = useI18n()
const ui = useUiStore()

async function copy() {
  try {
    await navigator.clipboard.writeText(props.value)
    ui.notify(t('backups.copied'))
  } catch {
    ui.notify(t('invites.copyFailed'), 'error')
  }
}
</script>

<template>
  <v-text-field :model-value="value" :label="label" readonly hide-details :append-inner-icon="mdiContentCopy" @click:append-inner="copy" />
</template>
