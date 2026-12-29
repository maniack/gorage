<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { backupsApi, type Recovery } from './api'
import CopyField from './CopyField.vue'

// For the owner and rescuers: who asked for their data, and the command that
// opens it on their own computer.
const props = defineProps<{ id: number }>()
const { t, locale } = useI18n()
const ui = useUiStore()
const api = backupsApi(useAuthStore().api)

const list = ref<Recovery[]>([])
const command = ref('')
const busy = ref(false)
const color: Record<Recovery['status'], string> = { requested: 'warning', done: 'success', refused: 'error' }

onMounted(async () => {
  try {
    list.value = await api.recoveries(props.id)
  } catch {
    ui.notify(t('errors.generic'), 'error')
  }
})

async function getCode() {
  busy.value = true
  try {
    command.value = `gorage rescue open --key rescue.key ${(await api.rescueCode(props.id)).code}`
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card class="mb-4" :title="$t('kept.requests')" data-testid="rescue-card">
    <v-card-text>
      <p class="text-body-medium">{{ $t('kept.requestsHint') }}</p>
    </v-card-text>
    <v-list v-if="list.length" lines="two">
      <v-list-item v-for="(r, i) in list" :key="i" :title="r.display_name" data-testid="recovery">
        <v-list-item-subtitle>
          <a v-if="r.tg_username" :href="`https://t.me/${r.tg_username}`" target="_blank" rel="noopener noreferrer">@{{ r.tg_username }}</a>
          {{ formatDateTime(r.created_at, locale) }}
        </v-list-item-subtitle>
        <template #append><v-chip size="small" variant="tonal" :color="color[r.status]">{{ $t(`kept.status.${r.status}`) }}</v-chip></template>
      </v-list-item>
    </v-list>
    <v-card-text v-else class="text-medium-emphasis">{{ $t('kept.noRequests') }}</v-card-text>
    <v-card-text>
      <CopyField v-if="command" :label="$t('kept.command')" :value="command" data-testid="rescue-command" />
      <v-btn v-else color="primary" variant="tonal" :loading="busy" data-testid="rescue-code" @click="getCode">{{ $t('kept.getCommand') }}</v-btn>
      <p v-if="command" class="text-body-medium text-medium-emphasis mt-2">{{ $t('kept.commandHint') }}</p>
    </v-card-text>
  </v-card>
</template>
