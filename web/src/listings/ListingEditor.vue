<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import type { Community, ListingInput, Photo, PriceType, Visibility } from '../api/types'
import { communitiesApi } from '../communities/api'
import CurrencySelect from '../components/CurrencySelect.vue'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { isAmount, normalizeAmount } from './amount'
import { listingsApi } from './api'
import { CATEGORIES, CONDITIONS } from './catalog'
import PhotoManager from './PhotoManager.vue'
import LoadError from '../components/LoadError.vue'

// Create when id is absent, edit otherwise.
const props = defineProps<{ id?: string }>()
const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const api = listingsApi(auth.api)

const title = ref('')
const description = ref('')
const category = ref<string | null>(null)
const condition = ref<string>('good')
const priceType = ref<PriceType>('fixed')
const amount = ref('')
const currency = ref<string | null>(auth.me?.preferred_currency ?? null)
const visibility = ref<Visibility>('communities')
const selected = ref<number[]>([])
const status = ref<'draft' | 'active'>('active')
const photos = ref<Photo[]>([])
const pending = ref<File[]>([])

const communities = ref<Community[]>([])
const loading = ref(true)
const notMember = ref(false)
const busy = ref(false)
const error = ref('')
// Reserved or sold listings are frozen: the reservation's terms are binding.
const locked = ref<'' | 'reserved' | 'sold'>('')

// An empty form must not be offered for a listing that could not be loaded:
// saving it would overwrite the listing.
const failed = ref(false)
async function load() {
  failed.value = false
  loading.value = true
  try {
    communities.value = (await communitiesApi(auth.api).list()).filter((c) => c.membership?.status === 'active' && !c.moved)
    notMember.value = communities.value.length === 0
    selected.value = communities.value.map((c) => c.id)
    if (props.id) {
      const l = await api.get(Number(props.id))
      locked.value = l.status === 'reserved' || l.status === 'sold' ? l.status : ''
      title.value = l.title
      description.value = l.description
      category.value = l.category
      condition.value = l.condition
      priceType.value = l.price_type
      amount.value = l.price_amount ?? ''
      currency.value = l.currency ?? currency.value
      visibility.value = l.visibility
      status.value = l.status === 'draft' ? 'draft' : 'active'
      if (l.visibility === 'communities') selected.value = (l.communities ?? []).map((c) => c.id)
      photos.value = l.photos ?? []
    }
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(load)

const categoryItems = computed(() => CATEGORIES.map((c) => ({ value: c, title: t(`category.${c}`) })))
const conditionItems = computed(() => CONDITIONS.map((c) => ({ value: c, title: t(`condition.${c}`) })))
const amountRule = (v: string) => isAmount(v, currency.value) || t('listings.amountHint')
const valid = computed(
  () =>
    title.value.trim() !== '' &&
    !!category.value &&
    (priceType.value === 'free' || (amountRule(amount.value) === true && !!currency.value)) &&
    (visibility.value === 'instance' || selected.value.length > 0),
)

function body(): ListingInput {
  const b: ListingInput = {
    title: title.value.trim(),
    description: description.value.trim(),
    category: category.value!,
    condition: condition.value,
    price_type: priceType.value,
    visibility: visibility.value,
  }
  if (priceType.value !== 'free') {
    b.price_amount = normalizeAmount(amount.value, currency.value)
    b.currency = currency.value!
  }
  if (visibility.value === 'communities') b.community_ids = selected.value
  return b
}

async function save(target: 'draft' | 'active') {
  busy.value = true
  error.value = ''
  try {
    const l = props.id ? await api.update(Number(props.id), { ...body(), status: target }) : await api.create({ ...body(), status: target })
    // Photos chosen before the listing existed are uploaded now, in order.
    let failed = 0
    for (const f of pending.value) {
      try {
        await api.uploadPhoto(l.id, f)
      } catch {
        failed++
      }
    }
    pending.value = []
    if (failed) {
      ui.notify(t('photos.someFailed', { n: failed }), 'error')
      await router.replace({ name: 'listing-edit', params: { id: l.id } })
      return
    }
    ui.notify(target === 'draft' ? t('listings.savedDraft') : t('listings.published'))
    await router.replace({ name: 'listing', params: { id: l.id } })
  } catch (e) {
    error.value = e instanceof ApiError && e.status === 422 ? `${t('listings.invalid')}: ${e.message}` : t('errors.generic')
  } finally {
    busy.value = false
  }
}

async function archive() {
  if (!props.id) return
  busy.value = true
  try {
    await api.update(Number(props.id), { status: 'archived' })
    ui.notify(t('listings.archived'))
    await router.replace({ name: 'my-listings' })
  } catch {
    error.value = t('errors.generic')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <h1 class="text-headline-small mb-4">{{ id ? $t('listings.editTitle') : $t('listings.newTitle') }}</h1>
  <v-progress-linear v-if="loading" indeterminate color="primary" />
  <LoadError v-else-if="failed" @retry="load" />
  <v-alert v-else-if="locked" type="info" variant="tonal" :title="$t('listings.lockedTitle')" data-testid="editor-locked">
    {{ $t(locked === 'sold' ? 'listings.lockedSold' : 'listings.lockedReserved') }}
    <div class="mt-3"><v-btn variant="tonal" :to="{ name: 'listing', params: { id } }">{{ $t('listings.backToListing') }}</v-btn></div>
  </v-alert>
  <v-alert v-else-if="notMember" type="info" variant="tonal">{{ $t('listings.joinFirst') }}</v-alert>

  <v-form v-else @submit.prevent="save('active')">
    <v-row>
      <v-col cols="12" md="7">
        <v-card class="mb-4" :title="$t('listings.about')">
          <v-card-text class="d-flex flex-column ga-3">
            <v-text-field v-model="title" :label="$t('listings.titleLabel')" maxlength="120" counter data-testid="editor-title" />
            <v-textarea v-model="description" :label="$t('listings.description')" rows="4" auto-grow maxlength="5000" variant="outlined" data-testid="editor-description" />
            <v-row dense>
              <v-col cols="12" sm="6">
                <v-select v-model="category" :items="categoryItems" :label="$t('listings.category')" variant="outlined" density="comfortable" hide-details data-testid="editor-category" />
              </v-col>
              <v-col cols="12" sm="6">
                <v-select v-model="condition" :items="conditionItems" :label="$t('listings.condition')" variant="outlined" density="comfortable" hide-details />
              </v-col>
            </v-row>
          </v-card-text>
        </v-card>

        <v-card :title="$t('photos.title')" class="mb-4">
          <v-card-text>
            <PhotoManager v-model:photos="photos" v-model:pending="pending" :listing-id="id ? Number(id) : undefined" />
          </v-card-text>
        </v-card>

        <v-card :title="$t('listings.price')">
          <v-card-text>
            <v-btn-toggle v-model="priceType" mandatory divided variant="outlined" color="primary" density="comfortable" class="mb-4" data-testid="editor-price-type">
              <v-btn v-for="p in ['fixed', 'negotiable', 'free']" :key="p" :value="p">{{ $t(`priceType.${p}`) }}</v-btn>
            </v-btn-toggle>
            <v-row v-if="priceType !== 'free'" dense>
              <v-col cols="12" sm="5">
                <v-text-field v-model="amount" :label="$t('listings.amount')" :rules="[amountRule]" inputmode="decimal" hide-details="auto" data-testid="editor-amount" />
              </v-col>
              <v-col cols="12" sm="7">
                <CurrencySelect v-model="currency" />
              </v-col>
            </v-row>
          </v-card-text>
        </v-card>
      </v-col>

      <v-col cols="12" md="5">
        <v-card :title="$t('listings.visibleTo')" class="mb-4">
          <v-card-text>
            <!-- Two radio groups share one model so that the community checkboxes
                 sit right under their option. The checkboxes must stay outside
                 v-radio-group: inside it they inherit the group's model and
                 render unchecked. -->
            <div data-testid="editor-visibility">
              <v-radio-group v-model="visibility" hide-details>
                <v-radio value="communities" :label="$t('visibility.communities')" />
              </v-radio-group>
              <div v-if="visibility === 'communities'" class="ml-8 mb-2" data-testid="editor-communities">
                <v-checkbox v-for="c in communities" :key="c.id" v-model="selected" :value="c.id" :label="c.title" density="compact" hide-details />
                <div v-if="selected.length === 0" class="text-body-small text-error">{{ $t('listings.pickCommunity') }}</div>
              </div>
              <v-radio-group v-model="visibility" hide-details>
                <v-radio value="instance" :label="$t('visibility.instance')" />
              </v-radio-group>
              <div v-if="visibility === 'instance'" class="text-body-small text-medium-emphasis ml-8">{{ $t('visibility.instanceHint') }}</div>
            </div>
          </v-card-text>
        </v-card>

        <v-alert v-if="error" type="error" variant="tonal" class="mb-4">{{ error }}</v-alert>
        <div class="d-flex flex-column ga-2">
          <v-btn type="submit" color="primary" variant="flat" size="large" :disabled="!valid" :loading="busy" data-testid="editor-publish">
            {{ id && status === 'active' ? $t('common.save') : $t('listings.publish') }}
          </v-btn>
          <v-btn v-if="!id || status === 'draft'" variant="tonal" :disabled="!valid || busy" data-testid="editor-draft" @click="save('draft')">
            {{ $t('listings.saveDraft') }}
          </v-btn>
          <v-btn v-if="id" variant="text" color="error" :disabled="busy" data-testid="editor-archive" @click="archive">{{ $t('listings.archive') }}</v-btn>
        </div>
      </v-col>
    </v-row>
  </v-form>
</template>
