<script setup lang="ts">
import { mdiCheckCircleOutline, mdiClockOutline, mdiMessageOutline, mdiQrcode, mdiSend, mdiThumbDownOutline, mdiThumbUpOutline } from '@mdi/js'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Deal } from '../api/types'
import ExperiencedBadge from '../components/ExperiencedBadge.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { formatDate } from '../format'
import ApproxPrice from '../components/ApproxPrice.vue'
import { formatPrice } from '../listings/price'
import { useAuthStore } from '../stores/auth'
import { RECONNECTED, useLiveStore } from '../stores/live'
import { useUiStore } from '../stores/ui'
import { dealsApi } from './api'
import LoadError from '../components/LoadError.vue'
import HandoverCode from './HandoverCode.vue'
import { useRoute, useRouter } from 'vue-router'

const props = defineProps<{ id: string }>()
const route = useRoute()
const router = useRouter()
// From the buyer's QR code. It leaves the address bar at once: such links get
// shared and kept in the history.
const scanned = ref(typeof route.query.code === 'string' ? route.query.code : '')
if (route.query.code !== undefined) void router.replace({ query: {} })
const { t, locale } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const live = useLiveStore()
const api = dealsApi(auth.api)

const deal = ref<Deal | null>(null)
const missing = ref(false)
const failed = ref(false)
const busy = ref(false)
const confirmCancel = ref(false)
const positive = ref<boolean | null>(null)
const text = ref('')

async function load() {
  missing.value = failed.value = false
  try {
    deal.value = await api.get(Number(props.id))
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else failed.value = true
  }
}
let off: (() => void)[] = []
onMounted(() => {
  void load()
  off = [
    live.on('deal', (data) => {
      if ((data as { deal_id?: number }).deal_id === Number(props.id)) void load()
    }),
    live.on(RECONNECTED, () => void load()),
  ]
})
onBeforeUnmount(() => off.forEach((f) => f()))
watch(() => props.id, load)

const myReview = computed(() => deal.value?.reviews.find((r) => r.author_id === auth.me?.id))
const theirReview = computed(() => deal.value?.reviews.find((r) => r.author_id !== auth.me?.id))
const statusColor: Record<string, string> = { reserved: 'warning', completed: 'success', cancelled: 'grey' }

// Each side confirms the hand-over; the deal completes once both have.
const myConfirm = computed(() => (deal.value?.role === 'seller' ? deal.value.seller_confirmed_at : deal.value?.buyer_confirmed_at) ?? null)
const theirConfirm = computed(() => (deal.value?.role === 'seller' ? deal.value.buyer_confirmed_at : deal.value?.seller_confirmed_at) ?? null)

async function act(kind: 'confirm' | 'cancel') {
  busy.value = true
  try {
    deal.value = kind === 'confirm' ? await api.confirm(Number(props.id)) : await api.cancel(Number(props.id))
    ui.notify(t(kind === 'cancel' ? 'deal.cancelledToast' : deal.value.status === 'completed' ? 'deal.completedToast' : 'deal.confirmedToast'))
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
    confirmCancel.value = false
  }
}

function handedOver(d: Deal) {
  deal.value = d
  ui.notify(t('deal.completedToast'))
}

async function sendReview() {
  if (positive.value === null) return
  busy.value = true
  try {
    await api.review(Number(props.id), positive.value, text.value.trim())
    await load()
    ui.notify(t('deal.reviewThanks'))
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}

// The seller reserved at a price the buyer had not agreed to.
const priceWarning = computed(() => {
  const d = deal.value
  if (!d || d.status !== 'reserved' || !d.agreed_price || !d.currency) return ''
  const before = d.accepted_price ?? d.consent_price
  if (!before) return ''
  const side = d.role === 'buyer' ? 'Buyer' : 'Seller'
  const words = { accepted: formatPrice(before, d.currency, locale.value), price: formatPrice(d.agreed_price, d.currency, locale.value) }
  const text = t(d.accepted_price ? `deal.priceChanged${side}` : `deal.priceRaised${side}`, words)
  return d.free_cancel_until ? `${text} ${t(`deal.freeCancel${side}`, { date: formatDate(d.free_cancel_until, locale.value) })}` : text
})
</script>

<template>
  <v-empty-state v-if="missing" :title="$t('deal.notFound')" />
  <LoadError v-else-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!deal" indeterminate color="primary" />

  <v-row v-else>
    <v-col cols="12" md="7">
      <v-card class="mb-4">
        <v-list-item :to="{ name: 'listing', params: { id: deal.listing.id } }" class="py-3">
          <template #prepend>
            <v-avatar rounded="lg" size="56" color="primary" variant="tonal" class="mr-2">
              <v-img v-if="deal.listing.cover_url" :src="deal.listing.cover_url" cover />
            </v-avatar>
          </template>
          <v-list-item-title class="text-h6">{{ deal.listing.title }}</v-list-item-title>
          <v-list-item-subtitle>
            <template v-if="deal.agreed_price && deal.currency">{{ $t(deal.accepted_price || deal.consent_price ? 'deal.reservedAt' : 'deal.agreed') }}: <b>{{ formatPrice(deal.agreed_price, deal.currency, locale) }}</b> <ApproxPrice :amount="deal.agreed_price" :currency="deal.currency" /> · </template>
            {{ $t('deal.since', { date: formatDate(deal.created_at, locale) }) }}
          </v-list-item-subtitle>
          <template #append>
            <div class="d-flex flex-column align-end ga-1">
              <v-chip :color="statusColor[deal.status]" variant="tonal" data-testid="deal-status">{{ $t(`deal.status.${deal.status}`) }}</v-chip>
            </div>
          </template>
        </v-list-item>
        <v-card-text v-if="deal.auto_completed || deal.met || deal.status === 'cancelled'" class="pt-0">
          <span v-if="deal.status === 'cancelled'" class="text-caption text-medium-emphasis" data-testid="deal-cancelled-by">
            {{ $t(deal.cancelled_by_me ? 'deal.cancelledByMe' : 'deal.cancelledByThem') }}<template v-if="deal.cancelled_for_price">. {{ $t(deal.role === 'buyer' ? 'deal.notCounted' : 'deal.countedToYou') }}</template>
          </span>
          <v-chip v-if="deal.auto_completed" size="small" variant="tonal" :prepend-icon="mdiClockOutline" data-testid="deal-auto">{{ $t('deal.auto') }}</v-chip>
          <v-chip v-if="deal.met" size="small" color="success" variant="tonal" :prepend-icon="mdiQrcode" data-testid="deal-met">{{ $t('handover.met') }}</v-chip>
        </v-card-text>
        <v-card-text v-if="priceWarning" class="pt-0">
          <v-alert type="warning" variant="tonal" density="compact" data-testid="deal-price-changed">
            <span class="text-high-emphasis">{{ priceWarning }}</span>
          </v-alert>
        </v-card-text>
      </v-card>

      <v-card :title="$t(deal.role === 'buyer' ? 'deal.seller' : 'deal.buyer')" class="mb-4">
        <v-list-item :to="{ name: 'profile', params: { id: deal.counterpart.id } }">
          <template #prepend><UserAvatar :name="deal.counterpart.display_name" :url="deal.counterpart.avatar_url" /></template>
          <v-list-item-title class="font-weight-medium">{{ deal.counterpart.display_name ?? $t(`person.${deal.role === 'buyer' ? 'seller' : 'buyer'}`) }}</v-list-item-title>
          <v-list-item-subtitle v-if="deal.contact">{{ deal.contact.name }}</v-list-item-subtitle>
          <ExperiencedBadge v-if="deal.counterpart_experienced" class="mt-1" />
        </v-list-item>
        <v-card-text>
          <template v-if="deal.contact">
            <p class="mb-3">{{ $t('deal.contactText') }}</p>
            <v-btn color="primary" variant="flat" :href="deal.contact.link" target="_blank" rel="noopener" :prepend-icon="mdiSend" data-testid="deal-contact">
              {{ $t('deal.writeTelegram') }}
            </v-btn>
            <p v-if="!deal.contact.username" class="text-caption text-medium-emphasis mt-2">{{ $t('deal.noUsername') }}</p>
          </template>
          <p v-else class="text-medium-emphasis">{{ $t('deal.contactHidden') }}</p>
          <v-btn v-if="deal.conversation_id" variant="tonal" class="mt-3" :prepend-icon="mdiMessageOutline" :to="{ name: 'conversation', params: { id: deal.conversation_id } }">
            {{ $t('chat.open') }}
          </v-btn>
        </v-card-text>
      </v-card>
    </v-col>

    <v-col cols="12" md="5">
      <v-card v-if="deal.status === 'reserved'" :title="$t('deal.next')">
        <v-card-text>
          <v-alert v-if="myConfirm" type="info" variant="tonal" density="compact" :icon="mdiClockOutline" data-testid="deal-waiting">
            {{ $t(deal.role === 'seller' ? 'deal.waitingBuyer' : 'deal.waitingSeller', { date: deal.autoconfirm_at ? formatDate(deal.autoconfirm_at, locale) : '' }) }}
          </v-alert>
          <v-alert v-else-if="theirConfirm" type="warning" variant="tonal" density="compact" data-testid="deal-their-confirm">
            {{ $t(deal.role === 'seller' ? 'deal.buyerConfirmed' : 'deal.sellerConfirmed') }}
          </v-alert>
          <template v-else>{{ $t(deal.role === 'seller' ? 'deal.sellerHint' : 'deal.buyerHint') }}</template>
          <p class="text-caption text-medium-emphasis mt-2">{{ $t('deal.lockHint') }}</p>
        </v-card-text>
        <v-card-text v-if="deal.code_works" class="pt-0">
          <HandoverCode :deal="deal" :scanned="scanned" @done="handedOver" />
          <div class="text-caption text-medium-emphasis text-center mt-3">{{ $t('handover.or') }}</div>
        </v-card-text>
        <v-card-actions class="px-4 pb-4 d-flex flex-column ga-2">
          <v-btn v-if="!myConfirm" block color="success" variant="flat" :prepend-icon="mdiCheckCircleOutline" :loading="busy" data-testid="deal-confirm" @click="act('confirm')">
            {{ $t(deal.role === 'seller' ? 'deal.handedOver' : 'deal.received') }}
          </v-btn>
          <v-btn block variant="tonal" color="error" :disabled="busy" data-testid="deal-cancel" @click="confirmCancel = true">{{ $t('deal.cancel') }}</v-btn>
        </v-card-actions>
      </v-card>

      <v-card v-if="deal.status === 'completed'" :title="$t('deal.review')">
        <v-card-text v-if="myReview" data-testid="my-review">
          <v-icon :icon="myReview.positive ? mdiThumbUpOutline : mdiThumbDownOutline" :color="myReview.positive ? 'success' : 'error'" class="mr-1" />
          {{ myReview.text || $t('deal.noText') }}
        </v-card-text>
        <v-card-text v-else>
          <p class="mb-3">{{ $t('deal.reviewAsk', { name: deal.counterpart.display_name }) }}</p>
          <v-btn-toggle v-model="positive" mandatory divided variant="outlined" class="mb-3" data-testid="review-verdict">
            <v-btn :value="true" :prepend-icon="mdiThumbUpOutline" color="success">{{ $t('deal.good') }}</v-btn>
            <v-btn :value="false" :prepend-icon="mdiThumbDownOutline" color="error">{{ $t('deal.bad') }}</v-btn>
          </v-btn-toggle>
          <v-textarea v-model="text" :label="$t('deal.reviewText')" rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="review-text" />
          <v-btn block color="primary" variant="flat" :disabled="positive === null" :loading="busy" data-testid="review-send" @click="sendReview">{{ $t('chat.send') }}</v-btn>
        </v-card-text>
        <v-card-text v-if="theirReview" class="pt-0 text-medium-emphasis">
          {{ $t('deal.theirReview', { name: deal.counterpart.display_name }) }}:
          <v-icon :icon="theirReview.positive ? mdiThumbUpOutline : mdiThumbDownOutline" size="18" /> {{ theirReview.text }}
        </v-card-text>
      </v-card>
    </v-col>
  </v-row>

  <v-dialog v-model="confirmCancel" max-width="440">
    <v-card :title="$t('deal.cancelTitle')" :text="$t('deal.cancelText') + (deal?.role === 'buyer' && deal.free_cancel_until ? ' ' + $t('deal.notCounted') + '.' : '')">
      <v-card-actions>
        <v-spacer />
        <v-btn @click="confirmCancel = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :loading="busy" data-testid="deal-cancel-confirm" @click="act('cancel')">{{ $t('deal.cancel') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
