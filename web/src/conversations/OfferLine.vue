<script setup lang="ts">
import { mdiCashMultiple, mdiCheck } from '@mdi/js'
import { useI18n } from 'vue-i18n'
import type { ChatMessage } from '../api/types'
import ApproxPrice from '../components/ApproxPrice.vue'
import { formatPrice } from '../listings/price'

// standing: the last offer of the chat, the only one that can be accepted.
defineProps<{ message: ChatMessage; currency: string; standing: boolean; canAccept: boolean; loading: boolean }>()
defineEmits<{ accept: [] }>()
const { locale } = useI18n()
</script>

<template>
  <div class="offer mb-1" data-testid="message-offer">
    <v-icon :icon="mdiCashMultiple" size="18" class="mr-1" /><span>{{ $t('chat.offer') }}:</span>{{ ' ' }}<b class="text-no-wrap">{{ formatPrice(message.offer_amount!, currency, locale) }}</b>{{ ' ' }}<ApproxPrice :amount="message.offer_amount" :currency="currency" />
  </div>
  <div v-if="standing && message.accepted_at" class="offer mb-1" data-testid="offer-accepted">
    <v-icon :icon="mdiCheck" size="18" class="mr-1" />{{ $t('chat.offerAccepted') }}
  </div>
  <v-btn v-else-if="canAccept" class="my-1" size="small" color="primary" variant="flat" :prepend-icon="mdiCheck" :loading="loading" data-testid="offer-accept" @click="$emit('accept')">
    {{ $t('chat.acceptOffer') }}
  </v-btn>
</template>

<style scoped>
.offer {
  white-space: normal;
}
</style>
