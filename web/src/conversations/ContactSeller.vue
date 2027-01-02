<script setup lang="ts">
import { mdiCashMultiple, mdiHandWaveOutline, mdiMessageOutline } from '@mdi/js'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import type { Listing } from '../api/types'
import { isAmount, normalizeAmount } from '../listings/amount'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { conversationsApi } from './api'

// "I want it" / "I offer" on a listing page, or a link to the existing chat.
const props = defineProps<{ listing: Listing }>()
const { t } = useI18n()
const router = useRouter()
const ui = useUiStore()
const api = conversationsApi(useAuthStore().api)

const dialog = ref<'want' | 'offer' | null>(null)
const message = ref('')
const amount = ref('')
const busy = ref(false)
const open = computed({ get: () => dialog.value !== null, set: (v) => (v ? null : (dialog.value = null)) })
const amountRule = (v: string) => isAmount(v, props.listing.currency) || t('listings.amountHint')

function ask(kind: 'want' | 'offer') {
  dialog.value = kind
  message.value = kind === 'want' ? t('chat.wantText') : ''
  amount.value = ''
}

async function submit() {
  busy.value = true
  try {
    const r = await api.start(props.listing.id, {
      body: message.value.trim(),
      ...(dialog.value === 'offer' ? { offer_amount: normalizeAmount(amount.value, props.listing.currency) } : {}),
    })
    dialog.value = null
    await router.push({ name: 'conversation', params: { id: r.conversation_id } })
  } catch (e) {
    ui.notify(e instanceof ApiError && e.status === 422 ? e.message : t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="d-flex flex-column ga-2">
    <v-btn
      v-if="listing.conversation_id"
      color="primary"
      variant="flat"
      block
      :prepend-icon="mdiMessageOutline"
      :to="{ name: 'conversation', params: { id: listing.conversation_id } }"
      data-testid="open-chat"
    >
      {{ $t('chat.open') }}
    </v-btn>
    <template v-else>
      <v-btn color="primary" variant="flat" block :prepend-icon="mdiHandWaveOutline" data-testid="want" @click="ask('want')">{{ $t('chat.want') }}</v-btn>
      <v-btn v-if="listing.price_type === 'negotiable'" variant="tonal" block :prepend-icon="mdiCashMultiple" data-testid="offer" @click="ask('offer')">
        {{ $t('chat.makeOffer') }}
      </v-btn>
    </template>
    <div class="text-body-small text-medium-emphasis">{{ $t('chat.privacy') }}</div>
  </div>

  <v-dialog v-model="open" max-width="480">
    <v-card :title="dialog === 'offer' ? $t('chat.makeOffer') : $t('chat.want')">
      <v-form @submit.prevent="submit">
        <v-card-text class="d-flex flex-column ga-3">
          <v-text-field
            v-if="dialog === 'offer'"
            v-model="amount"
            :label="$t('chat.offerAmount', { currency: listing.currency })"
            :rules="[amountRule]"
            inputmode="decimal"
            autofocus
            data-testid="start-amount"
          />
          <v-textarea v-model="message" :label="$t('chat.message')" rows="3" auto-grow variant="outlined" maxlength="2000" data-testid="start-message" />
        </v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn @click="dialog = null">{{ $t('common.cancel') }}</v-btn>
          <v-btn
            type="submit"
            color="primary"
            variant="flat"
            :loading="busy"
            :disabled="dialog === 'offer' ? amountRule(amount) !== true : !message.trim()"
            data-testid="start-send"
          >
            {{ $t('chat.send') }}
          </v-btn>
        </v-card-actions>
      </v-form>
    </v-card>
  </v-dialog>
</template>
