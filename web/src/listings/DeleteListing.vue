<script setup lang="ts">
import { mdiDeleteOutline } from '@mdi/js'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import type { Listing } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { listingsApi } from './api'

const props = defineProps<{ listing: Listing }>()
const { t } = useI18n()
const router = useRouter()
const ui = useUiStore()
const api = listingsApi(useAuthStore().api)
const asking = ref(false)
const busy = ref(false)

async function remove() {
  busy.value = true
  try {
    await api.remove(props.listing.id)
    asking.value = false
    ui.notify(t('listings.deleted'))
    await router.replace({ name: 'my-listings' })
  } catch (e) {
    ui.notify(t(e instanceof ApiError && e.status === 409 ? 'listings.deleteRefused' : 'errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-btn variant="text" color="error" block :prepend-icon="mdiDeleteOutline" data-testid="delete-listing" @click="asking = true">{{ $t('listings.delete') }}</v-btn>
  <v-dialog v-model="asking" max-width="460">
    <v-card :title="$t('listings.deleteTitle')" :subtitle="listing.title">
      <v-card-text>{{ $t('listings.deleteText') }}</v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="asking = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :loading="busy" data-testid="delete-confirm" @click="remove">{{ $t('listings.delete') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
