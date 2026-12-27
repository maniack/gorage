<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { backupsApi } from './api'

// The admin's consent that connected servers tell others about this one.
const { t } = useI18n()
const ui = useUiStore()
const api = backupsApi(useAuthStore().api)
const on = ref<boolean | null>(null)
const loaded = ref(false)
const busy = ref(false)

onMounted(async () => {
  try {
    on.value = (await api.server()).introduce
    loaded.value = true
  } catch {
    ui.notify(t('errors.generic'), 'error')
  }
})

async function set(v: boolean) {
  busy.value = true
  try {
    await api.introduce(v)
    on.value = v
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-switch
    v-if="loaded"
    :model-value="on === true"
    :label="$t('servers.introduce')"
    :hint="$t(on ? 'servers.introduceOn' : 'servers.introduceOff')"
    :loading="busy"
    :disabled="busy"
    persistent-hint
    color="primary"
    data-testid="introduce"
    @update:model-value="set($event === true)"
  />
</template>
