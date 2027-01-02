<script setup lang="ts">
import { mdiAlertOutline, mdiCashMultiple, mdiHandshakeOutline, mdiSend } from '@mdi/js'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { ChatMessage, Conversation, SafetyWarning } from '../api/types'
import ExperiencedBadge from '../components/ExperiencedBadge.vue'
import TrustChips from '../components/TrustChips.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { formatDateTime } from '../format'
import ApproxPrice from '../components/ApproxPrice.vue'
import { isAmount, normalizeAmount } from '../listings/amount'
import { listingPrice } from '../listings/price'
import { useAuthStore } from '../stores/auth'
import { useInboxStore } from '../stores/inbox'
import { RECONNECTED, useLiveStore } from '../stores/live'
import { useUiStore } from '../stores/ui'
import { dealsApi } from '../deals/api'
import { useRouter } from 'vue-router'
import { conversationsApi } from './api'
import LoadError from '../components/LoadError.vue'
import OfferLine from './OfferLine.vue'

const props = defineProps<{ id: string }>()
const { t, locale } = useI18n()
const api = conversationsApi(useAuthStore().api)
const inbox = useInboxStore()
const live = useLiveStore()
const ui = useUiStore()

const conv = ref<Conversation | null>(null)
const messages = ref<ChatMessage[]>([]) // oldest first
const older = ref<string | null>(null)
const missing = ref(false)
const failed = ref(false)
const body = ref('')
const offer = ref('')
const offering = ref(false)
const sending = ref(false)
const list = ref<HTMLElement | null>(null)

const counterpartRole = computed(() => (conv.value?.role === 'buyer' ? 'seller' : 'buyer'))
const reserveLabel = computed(() => {
  const name = conv.value?.counterpart.display_name
  return name ? t('deal.reserveFor', { name }) : t('deal.reserveForBuyer')
})
// "phone" and "messenger" share one text: show it once.
function warningText(ws: SafetyWarning[]): string {
  return ws
    .filter((w) => !(w === 'messenger' && ws.includes('phone')))
    .map((w) => t(`chat.warning.${w}`))
    .join(' ')
}
const canOffer = computed(() => conv.value?.listing.price_type === 'negotiable')
const amountRule = (v: string) => !v || isAmount(v, currency.value) || t('listings.amountHint')
const currency = computed(() => conv.value?.listing.currency ?? '')

function merge(page: ChatMessage[]) {
  const byId = new Map(messages.value.map((m) => [m.id, m]))
  for (const m of page) byId.set(m.id, m)
  messages.value = [...byId.values()].sort((a, b) => a.id - b.id)
}

async function scrollDown() {
  await nextTick()
  if (list.value) list.value.scrollTop = list.value.scrollHeight
}

async function loadLatest() {
  const page = await api.messages(Number(props.id))
  // More was missed than fits a page: start over rather than hide the gap.
  const known = new Set(messages.value.map((m) => m.id))
  if (known.size && page.next_cursor && !page.messages.some((m) => known.has(m.id))) {
    messages.value = []
    older.value = null
  }
  merge(page.messages)
  if (older.value === null && messages.value.length === page.messages.length) older.value = page.next_cursor
  void inbox.refresh() // the first page marked messages read
}

async function load() {
  missing.value = failed.value = false
  conv.value = null
  messages.value = []
  older.value = null
  try {
    conv.value = await api.get(Number(props.id))
    await loadLatest()
    await scrollDown()
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else failed.value = true
  }
}

async function loadOlder() {
  if (!older.value) return
  const page = await api.messages(Number(props.id), older.value)
  merge(page.messages)
  older.value = page.next_cursor
}

async function send() {
  const text = body.value.trim()
  const amount = offering.value ? normalizeAmount(offer.value, currency.value) : ''
  if (!text && !amount) return
  sending.value = true
  try {
    merge([await api.send(Number(props.id), { body: text, ...(amount ? { offer_amount: amount } : {}) })])
    body.value = ''
    offer.value = ''
    offering.value = false
    await scrollDown()
  } catch (e) {
    ui.notify(e instanceof ApiError && e.status === 422 ? e.message : t('errors.generic'), 'error')
  } finally {
    sending.value = false
  }
}

// Only the last offer can be accepted; the loaded messages have no gaps, so the
// last one among them is the last of the chat.
const standingOffer = computed(() => [...messages.value].reverse().find((m) => m.offer_amount))
const canAccept = computed(() => {
  const o = standingOffer.value
  return !!o && !o.mine && !o.accepted_at && canOffer.value && conv.value?.listing.status === 'active'
})
const accepting = ref(false)
async function accept(m: ChatMessage) {
  accepting.value = true
  try {
    merge([await api.accept(Number(props.id), m.id)])
  } catch (e) {
    const outdated = e instanceof ApiError && e.status === 409
    ui.notify(t(outdated ? 'chat.offerOutdated' : 'errors.generic'), 'error')
    if (outdated) void catchUp()
  } finally {
    accepting.value = false
  }
}

// The seller reserves the item for this buyer; the price starts at the one
// they agreed on, or the buyer's last offer, or the listing price.
const router = useRouter()
const deals = dealsApi(useAuthStore().api)
const reserving = ref(false)
const agreed = ref('')
const priceChanged = computed(() => !!conv.value?.agreed_amount && Number(normalizeAmount(agreed.value, currency.value)) !== Number(conv.value.agreed_amount))
// Above the agreed price, or above the listing's if nothing was agreed on.
const priceRaised = computed(() => Number(normalizeAmount(agreed.value, currency.value)) > Number(conv.value?.agreed_amount ?? conv.value?.listing.price_amount ?? Infinity))
const priceHint = computed(() => {
  const c = conv.value
  if (priceRaised.value) return t('deal.priceTooHigh')
  if (c?.agreed_amount) return t(priceChanged.value ? 'deal.priceDiffers' : 'deal.priceAgreed')
  return t(canOffer.value ? 'deal.priceNotAgreed' : 'deal.priceFixed')
})
async function openReserve() {
  try {
    conv.value = await api.get(Number(props.id)) // agreed or changed since the page was opened
  } catch {
    ui.notify(t('errors.generic'), 'error')
    return
  }
  const lastOffer = canOffer.value ? [...messages.value].reverse().find((m) => !m.mine && m.offer_amount) : undefined
  agreed.value = conv.value.agreed_amount ?? lastOffer?.offer_amount ?? conv.value.listing.price_amount ?? ''
  reserving.value = true
}
async function reserve() {
  if (!conv.value) return
  sending.value = true
  try {
    const d = await deals.reserve(conv.value.listing.id, conv.value.buyer_id, conv.value.listing.price_type === 'free' ? undefined : normalizeAmount(agreed.value, currency.value))
    reserving.value = false
    await router.push({ name: 'deal', params: { id: d.id } })
  } catch (e) {
    ui.notify(e instanceof ApiError && (e.status === 409 || e.status === 422) ? e.message : t('errors.generic'), 'error')
  } finally {
    sending.value = false
  }
}

// New messages without a reload of the page. Scrolls only if there are any, so
// that a reconnect does not pull somebody away from the history.
async function catchUp() {
  const last = messages.value.at(-1)?.id
  try {
    await loadLatest()
  } catch {
    return // the next event or reconnect tries again
  }
  if (messages.value.at(-1)?.id !== last) await scrollDown()
}

let off: (() => void)[] = []
onMounted(() => {
  void load()
  off = [
    live.on('message', (data) => {
      const d = data as { conversation_id?: number }
      if (d.conversation_id === Number(props.id)) void catchUp()
    }),
    live.on(RECONNECTED, () => void catchUp()),
  ]
})
onBeforeUnmount(() => off.forEach((f) => f()))
watch(() => props.id, load)
</script>

<template>
  <v-empty-state v-if="missing" :title="$t('chat.notFound')">
    <template #actions>
      <v-btn variant="tonal" color="primary" :to="{ name: 'conversations' }">{{ $t('nav.messages') }}</v-btn>
    </template>
  </v-empty-state>
  <LoadError v-else-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!conv" indeterminate color="primary" />

  <v-card v-else class="chat d-flex flex-column">
    <v-list-item :to="{ name: 'listing', params: { id: conv.listing.id } }" class="py-3" data-testid="chat-listing">
      <template #prepend>
        <v-avatar rounded="lg" size="44" color="primary" variant="tonal" class="mr-1">
          <v-img v-if="conv.listing.cover_url" :src="conv.listing.cover_url" cover />
        </v-avatar>
      </template>
      <v-list-item-title class="font-weight-medium">{{ conv.listing.title }}</v-list-item-title>
      <v-list-item-subtitle>
        {{ listingPrice(conv.listing, locale, $t('price.free')) }}
        <ApproxPrice :amount="conv.listing.price_amount" :currency="conv.listing.currency" /> ·
        <router-link :to="{ name: 'profile', params: { id: conv.counterpart.id } }" class="text-decoration-none" @click.stop
          ><UserAvatar :name="conv.counterpart.display_name" :url="conv.counterpart.avatar_url" size="16" class="mx-1" />{{
            conv.counterpart.display_name ?? $t(`person.${counterpartRole}`)
          }}</router-link
        >
        <template v-if="conv.counterpart.display_name">&nbsp;({{ $t(`chat.role.${counterpartRole}`) }})</template>
        <TrustChips v-if="conv.counterpart.trust && !conv.counterpart.display_name" :trust="conv.counterpart.trust" class="mt-1" />
      </v-list-item-subtitle>
    </v-list-item>
    <div v-if="conv.listing.status !== 'active' || conv.counterpart.trust?.experienced" class="px-4 pb-3 d-flex flex-wrap ga-2">
      <v-chip v-if="conv.listing.status !== 'active'" size="small" variant="tonal">{{ $t(`listingState.${conv.listing.status}`) }}</v-chip>
      <ExperiencedBadge v-if="conv.counterpart.trust?.experienced" />
    </div>
    <div v-if="conv.deal_id || (conv.role === 'seller' && conv.listing.status === 'active')" class="px-4 pb-3 d-flex ga-2 flex-wrap">
      <v-btn v-if="conv.deal_id" color="primary" variant="tonal" size="small" :prepend-icon="mdiHandshakeOutline" :to="{ name: 'deal', params: { id: conv.deal_id } }" data-testid="open-deal">
        {{ $t('deal.open') }}
      </v-btn>
      <v-btn v-else color="primary" variant="flat" size="small" :prepend-icon="mdiHandshakeOutline" data-testid="reserve" @click="openReserve">
        {{ reserveLabel }}
      </v-btn>
    </div>
    <v-divider />

    <div ref="list" class="messages flex-grow-1 pa-4" data-testid="messages">
      <div v-if="older" class="text-center mb-3">
        <v-btn size="small" variant="text" @click="loadOlder">{{ $t('chat.older') }}</v-btn>
      </div>
      <div v-if="conv.role === 'buyer'" class="text-body-small text-medium-emphasis text-center mb-3">{{ $t('chat.privacy') }}</div>
      <div v-for="m in messages" :key="m.id" class="d-flex mb-2" :class="m.mine ? 'justify-end' : 'justify-start'" data-testid="message">
        <div class="bubble" :class="m.mine ? 'mine' : 'theirs'">
          <OfferLine
            v-if="m.offer_amount"
            :message="m"
            :currency="currency"
            :standing="m.id === standingOffer?.id"
            :can-accept="canAccept && m.id === standingOffer?.id"
            :loading="accepting"
            @accept="accept(m)"
          />
          <div v-if="m.erased" class="font-italic" data-testid="message-erased">{{ $t('chat.erased') }}</div>
          <div v-if="m.body" class="body">{{ m.body }}</div>
          <div v-if="m.warnings?.length" class="warning mt-2" role="alert" data-testid="message-warning">
            <v-icon :icon="mdiAlertOutline" size="16" class="mr-1" /><b>{{ $t('chat.warning.title') }}.</b>&nbsp;{{ warningText(m.warnings) }}
          </div>
          <div class="meta">{{ formatDateTime(m.created_at, locale) }}<template v-if="m.mine && m.read_at"> · {{ $t('chat.read') }}</template></div>
        </div>
      </div>
    </div>

    <v-divider />
    <div v-if="conv.closed" class="pa-4 text-body-medium text-medium-emphasis text-center" data-testid="chat-closed">{{ $t('chat.closed') }}</div>
    <v-form v-else class="pa-3" @submit.prevent="send">
      <v-expand-transition>
        <v-text-field
          v-if="offering"
          v-model="offer"
          :label="$t('chat.offerAmount', { currency })"
          :rules="[amountRule]"
          inputmode="decimal"
          class="mb-2"
          hide-details="auto"
          autofocus
          data-testid="offer-amount"
        />
      </v-expand-transition>
      <div class="d-flex ga-2 align-end">
        <v-btn
          v-if="canOffer"
          :icon="mdiCashMultiple"
          :color="offering ? 'primary' : undefined"
          variant="tonal"
          :aria-label="$t('chat.makeOffer')"
          data-testid="offer-toggle"
          @click="offering = !offering"
        />
        <v-textarea
          v-model="body"
          :placeholder="$t('chat.placeholder')"
          rows="1"
          auto-grow
          max-rows="5"
          hide-details
          variant="outlined"
          density="comfortable"
          data-testid="composer"
          @keydown.enter.exact.prevent="send"
        />
        <v-btn type="submit" :icon="mdiSend" color="primary" variant="flat" :loading="sending" :aria-label="$t('chat.send')" data-testid="send" />
      </div>
    </v-form>
  </v-card>

  <v-dialog v-model="reserving" max-width="460">
    <v-card :title="reserveLabel" :subtitle="conv?.listing.title">
      <v-card-text>
        <p class="mb-3">{{ $t('deal.reserveText') }}</p>
        <v-text-field
          v-if="conv?.listing.price_type !== 'free'"
          v-model="agreed"
          :label="$t('deal.agreedLabel', { currency })"
          :rules="[amountRule]"
          :hint="priceHint"
          persistent-hint
          inputmode="decimal"
          data-testid="reserve-price"
        />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="reserving = false">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="primary" variant="flat" :loading="sending" data-testid="reserve-confirm" @click="reserve">{{ $t('deal.reserve') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>

<style scoped>
.chat {
  height: calc(100dvh - 160px);
  min-height: 420px;
}
.messages {
  overflow-y: auto;
}
.bubble {
  max-width: 75%;
  padding: 8px 12px;
  border-radius: 14px;
  white-space: pre-line;
  word-break: break-word;
}
.bubble.mine {
  background: rgb(var(--v-theme-primary));
  color: rgb(var(--v-theme-on-primary));
  border-bottom-right-radius: 4px;
}
/* The muted text colour is meant for the page, not for the coloured bubble. */
.bubble.mine :deep(.text-medium-emphasis) {
  color: inherit !important;
  opacity: 0.85;
}
.bubble.theirs {
  background: rgba(var(--v-theme-on-surface), 0.07);
  border-bottom-left-radius: 4px;
}
.warning {
  font-size: 0.8rem;
  white-space: normal;
  padding: 6px 8px;
  border-radius: 8px;
  background: rgba(var(--v-theme-warning), 0.18);
  border-left: 3px solid rgb(var(--v-theme-warning));
}
.meta {
  font-size: 0.7rem;
  opacity: 0.7;
  margin-top: 2px;
  text-align: right;
}
</style>
