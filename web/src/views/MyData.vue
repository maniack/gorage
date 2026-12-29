<script setup lang="ts">
import { mdiDownload } from '@mdi/js'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'

const { t } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const busy = ref(false)

// Through fetch: the session is a header, which a plain link cannot send.
async function download() {
  busy.value = true
  try {
    const url = URL.createObjectURL(await auth.api.file('/me/export'))
    const a = document.createElement('a')
    a.href = url
    a.download = 'garage-sale.zip'
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 60_000)
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card class="mt-4" :title="$t('settings.data')" data-testid="my-data">
    <v-card-text>
      <div class="text-body-2 mb-3">
        {{ $t('settings.dataText') }}
        <router-link :to="{ name: 'privacy' }">{{ $t('nav.privacy') }}</router-link>
      </div>
      <v-btn color="primary" variant="tonal" :prepend-icon="mdiDownload" :loading="busy" data-testid="export-data" @click="download">{{ $t('settings.export') }}</v-btn>
    </v-card-text>
  </v-card>
</template>
