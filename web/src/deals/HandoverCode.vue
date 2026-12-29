<script setup lang="ts">
import { mdiAlertOutline, mdiQrcode } from '@mdi/js'
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Deal } from '../api/types'
import QrCode from '../components/QrCode.vue'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { handoverLink } from '../telegram/startapp'
import { dealsApi } from './api'

// Optional: the buyer shows a code when they have the item, the seller scans
// it with an ordinary camera or types it, and the deal is done for both.
const props = defineProps<{ deal: Deal; scanned: string }>()
const emit = defineEmits<{ done: [deal: Deal] }>()
const { t } = useI18n()
const cfg = useConfigStore()
void cfg.load().catch(() => undefined)
const api = dealsApi(useAuthStore().api)

const shown = ref(false)
const box = ref<HTMLElement | null>(null)
async function show() {
  shown.value = true
  await nextTick()
  box.value?.scrollIntoView?.({ block: 'center' }) // else a phone's bottom bar covers it
}
const link = computed(() => (props.deal.handover_code ? handoverLink(cfg.config?.telegram_bot_username, props.deal.id, props.deal.handover_code) : ''))
const spaced = computed(() => props.deal.handover_code?.replace(/(...)(...)/, '$1 $2') ?? '')

const code = ref('')
const busy = ref(false)
const error = ref('')
watch(
  () => props.scanned,
  (v) => {
    if (/^\d{6}$/.test(v)) code.value = v
  },
  { immediate: true },
)
const digits = computed(() => code.value.replace(/\D/g, ''))

async function enter() {
  busy.value = true
  error.value = ''
  try {
    emit('done', await api.handOver(props.deal.id, digits.value))
  } catch (e) {
    error.value = t(e instanceof ApiError && e.code === 'wrong_code' ? 'handover.wrong' : 'errors.generic')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="deal.role === 'buyer' && deal.handover_code" data-testid="handover-buyer">
    <v-btn v-if="!shown" block color="primary" variant="tonal" :prepend-icon="mdiQrcode" data-testid="handover-show" @click="show">{{ $t('handover.show') }}</v-btn>
    <template v-else>
      <p class="mb-2">{{ $t('handover.buyerText') }}</p>
      <div ref="box">
        <QrCode :text="link" :label="$t('handover.qr')" class="mx-auto" />
        <div class="code text-center my-2" data-testid="handover-code">{{ spaced }}</div>
      </div>
      <v-alert type="warning" variant="tonal" density="compact" :icon="mdiAlertOutline">
        <span class="text-high-emphasis">{{ $t('handover.warning') }}</span>
      </v-alert>
      <v-btn block variant="text" class="mt-1" @click="shown = false">{{ $t('handover.hide') }}</v-btn>
    </template>
  </div>
  <v-form v-else-if="deal.role === 'seller' && deal.code_works" data-testid="handover-seller" @submit.prevent="enter">
    <p class="mb-2">{{ $t(scanned ? 'handover.scanned' : 'handover.sellerText') }}</p>
    <v-text-field
      v-model="code"
      :label="$t('handover.code')"
      :error-messages="error"
      inputmode="numeric"
      autocomplete="off"
      maxlength="7"
      hide-details="auto"
      data-testid="handover-input"
      @update:model-value="error = ''"
    />
    <v-btn type="submit" block color="success" variant="flat" class="mt-2" :disabled="digits.length !== 6" :loading="busy" data-testid="handover-enter">{{ $t('handover.confirm') }}</v-btn>
  </v-form>
</template>

<style scoped>
.code {
  font-size: 2rem;
  line-height: 1.3;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.08em;
}
</style>
