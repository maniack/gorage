<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Community } from '../api/types'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { communitiesApi } from './api'

// An offer of the owner's role waiting for an answer. The server shows it
// only to the owner and to the person it was made to.
const props = defineProps<{ community: Community; backups: boolean }>()
const emit = defineEmits<{ changed: []; accepted: [] }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = communitiesApi(auth.api)

const offer = computed(() => props.community.ownership_offer)
const mine = computed(() => offer.value?.user_id === auth.me?.id)
const busy = ref(false)

async function answer(accept: boolean) {
  busy.value = true
  try {
    if (accept) {
      await api.acceptOwnership(props.community.id)
      ui.notify(t('ownership.accepted'))
      emit('accepted')
    } else {
      await api.cancelOwnership(props.community.id)
    }
  } catch {
    ui.notify(t('errors.generic'), 'error') // withdrawn or expired meanwhile
  } finally {
    busy.value = false
    emit('changed')
  }
}
</script>

<template>
  <v-alert v-if="offer" type="info" variant="tonal" class="mb-4" data-testid="ownership-offer">
    <template v-if="mine">
      <p class="font-weight-medium">{{ $t('ownership.mineTitle') }}</p>
      <p>{{ $t('ownership.mineText', { date: formatDateTime(offer.expires_at, locale) }) }}</p>
      <p v-if="backups" class="mt-2">{{ $t('ownership.mineKey') }}</p>
      <div class="d-flex flex-wrap ga-2 mt-3">
        <v-btn color="primary" variant="flat" :loading="busy" data-testid="ownership-accept" @click="answer(true)">{{ $t('ownership.accept') }}</v-btn>
        <v-btn variant="outlined" :disabled="busy" data-testid="ownership-decline" @click="answer(false)">{{ $t('ownership.decline') }}</v-btn>
      </div>
    </template>
    <template v-else>
      <p>{{ $t('ownership.waiting', { name: offer.display_name, date: formatDateTime(offer.expires_at, locale) }) }}</p>
      <v-btn class="mt-3" variant="outlined" :loading="busy" data-testid="ownership-withdraw" @click="answer(false)">{{ $t('ownership.withdraw') }}</v-btn>
    </template>
  </v-alert>
</template>
