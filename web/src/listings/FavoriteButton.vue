<script setup lang="ts">
import { mdiHeart, mdiHeartOutline } from '@mdi/js'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Listing } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { listingsApi } from './api'

const props = defineProps<{ listing: Listing; size?: string }>()
const emit = defineEmits<{ changed: [boolean] }>()
const { t } = useI18n()
const api = listingsApi(useAuthStore().api)
const ui = useUiStore()
const busy = ref(false)

async function toggle() {
  const on = !props.listing.favorite
  busy.value = true
  try {
    await api.favorite(props.listing.id, on)
    emit('changed', on)
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-btn
    :icon="listing.favorite ? mdiHeart : mdiHeartOutline"
    :color="listing.favorite ? 'error' : undefined"
    variant="text"
    :size="size ?? 'small'"
    :loading="busy"
    :aria-label="listing.favorite ? $t('listings.unfavorite') : $t('listings.favorite')"
    :aria-pressed="listing.favorite"
    data-testid="favorite"
    @click.stop.prevent="toggle"
  />
</template>
