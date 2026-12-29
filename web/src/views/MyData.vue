<script setup lang="ts">
import { mdiAccountRemoveOutline } from '@mdi/js'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import ExportButton from './ExportButton.vue'

const DELAYS = [7, 14, 30]
const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const asking = ref(false)
const busy = ref(false)
const days = ref(DELAYS[1]!)
const refusal = ref('')

const savingMark = ref(false)
async function setMark(on: boolean | null) {
  savingMark.value = true
  try {
    await auth.updateMe({ mark_opt_out: !on })
    ui.notify(t('settings.saved'))
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    savingMark.value = false
  }
}

function ask() {
  refusal.value = ''
  asking.value = true
}
async function remove() {
  busy.value = true
  refusal.value = ''
  try {
    await auth.requestDeletion(days.value)
    asking.value = false
    await router.replace({ name: 'closing' })
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    refusal.value = t(code === 'owns_community' ? 'settings.deleteOwner' : code === 'open_deals' ? 'settings.deleteDeals' : 'errors.generic')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card class="mt-4" :title="$t('settings.data')" data-testid="my-data">
    <v-card-text>
      <div class="text-body-medium mb-3">
        {{ $t('settings.dataText') }}
        <router-link :to="{ name: 'privacy' }">{{ $t('nav.privacy') }}</router-link>
      </div>
      <v-switch
        :model-value="!auth.me?.mark_opt_out"
        :label="$t('settings.mark')"
        :hint="$t('settings.markHint')"
        persistent-hint
        :loading="savingMark"
        color="primary"
        density="comfortable"
        inset
        class="mb-4"
        data-testid="mark-switch"
        @update:model-value="setMark"
      />
      <div class="d-flex flex-wrap ga-2">
        <ExportButton />
        <v-btn color="error" variant="text" :prepend-icon="mdiAccountRemoveOutline" data-testid="delete-account" @click="ask">{{ $t('settings.deleteAccount') }}</v-btn>
      </div>
    </v-card-text>
  </v-card>
  <v-dialog v-model="asking" max-width="500">
    <v-card :title="$t('settings.deleteTitle')">
      <v-card-text>
        <p class="mb-3">{{ $t('settings.deleteText') }}</p>
        <v-radio-group v-model="days" :label="$t('settings.deleteWhen')" hide-details data-testid="delete-days">
          <v-radio v-for="d in DELAYS" :key="d" :value="d" :label="$t('settings.deleteIn', d)" />
        </v-radio-group>
        <v-alert v-if="refusal" type="warning" variant="tonal" class="mt-4" data-testid="delete-refusal">{{ refusal }}</v-alert>
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="asking = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :loading="busy" data-testid="delete-account-confirm" @click="remove">{{ $t('settings.deleteAccount') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
