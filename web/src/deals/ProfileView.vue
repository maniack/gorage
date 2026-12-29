<script setup lang="ts">
import { mdiFlagOutline, mdiThumbDownOutline, mdiThumbUpOutline } from '@mdi/js'
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Profile } from '../api/types'
import TrustChips from '../components/TrustChips.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { formatDate } from '../format'
import { useAuthStore } from '../stores/auth'
import MarkCard from '../moderation/MarkCard.vue'
import WarningsCard from '../moderation/WarningsCard.vue'
import BanButton from '../moderation/BanButton.vue'
import ReportDialog from '../moderation/ReportDialog.vue'
import { dealsApi } from './api'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ id: string }>()
const { locale } = useI18n()
const api = dealsApi(useAuthStore().api)
const profile = ref<Profile | null>(null)
const missing = ref(false)
const failed = ref(false)
const auth = useAuthStore()
const reporting = ref(false)

async function load() {
  missing.value = failed.value = false
  try {
    profile.value = await api.profile(Number(props.id))
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    else failed.value = true
  }
}
onMounted(load)
watch(() => props.id, load)
</script>

<template>
  <v-empty-state v-if="missing" :title="$t('profile.notFound')" :text="$t('profile.notFoundHint')" />
  <LoadError v-else-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!profile" indeterminate color="primary" />
  <template v-else>
    <ReportDialog v-model="reporting" target-type="user" :target-id="profile.id" />
    <div class="d-flex flex-wrap align-start ga-4 mb-4">
      <UserAvatar :name="profile.display_name" :url="profile.avatar_url" size="72" />
      <div class="who flex-grow-1">
        <h1 class="text-headline-small" data-testid="profile-name">
          {{ profile.display_name ?? $t('person.member') }}
          <v-chip v-if="profile.banned" color="error" size="small" variant="flat" class="ml-2" data-testid="profile-banned">{{ $t('profile.banned') }}</v-chip>
        </h1>
        <div class="text-body-medium text-medium-emphasis">{{ $t('profile.since', { date: formatDate(profile.member_since, locale) }) }}</div>
        <TrustChips v-if="profile.trust" :trust="profile.trust" listings vouching class="mt-1" />
        <div v-if="!profile.display_name" class="text-body-small text-medium-emphasis mt-1" data-testid="identity-hidden">{{ $t('trust.hiddenHint') }}</div>
      </div>
      <div v-if="profile.id !== auth.me?.id" class="d-flex flex-wrap ga-2">
        <v-btn variant="text" size="small" :prepend-icon="mdiFlagOutline" data-testid="report-user" @click="reporting = true">{{ $t('report.userTitle') }}</v-btn>
        <BanButton v-if="auth.me?.is_admin" v-model="profile.banned" :user-id="profile.id" />
      </div>
    </div>
    <v-row dense class="mb-4">
      <v-col v-for="(v, k) in { sold: profile.deals_as_seller, bought: profile.deals_as_buyer, positive: profile.positive, negative: profile.negative }" :key="k" cols="6" sm="3">
        <v-card class="text-center pa-3" :data-testid="'stat-' + k">
          <div class="text-headline-small font-weight-bold">{{ v }}</div>
          <div class="text-body-small text-medium-emphasis">{{ $t(`profile.${k}`) }}</div>
        </v-card>
      </v-col>
    </v-row>
    <MarkCard v-if="auth.me?.is_admin && profile.id !== auth.me.id" :user-id="profile.id" />
    <WarningsCard v-if="profile.id !== auth.me?.id" :user-id="profile.id" />
    <v-card :title="$t('profile.reviews')">
      <v-card-text v-if="profile.reviews.length === 0" class="text-medium-emphasis">{{ $t('profile.noReviews') }}</v-card-text>
      <v-list v-else lines="three">
        <v-list-item v-for="(r, i) in profile.reviews" :key="i" data-testid="profile-review">
          <template #prepend>
            <v-icon :icon="r.positive ? mdiThumbUpOutline : mdiThumbDownOutline" :color="r.positive ? 'success' : 'error'" />
          </template>
          <v-list-item-title class="text-wrap">
            <template v-if="r.author.display_name">{{ r.author.display_name }} <span class="text-medium-emphasis">({{ $t(`chat.role.${r.author_was}`) }})</span></template>
            <template v-else>{{ $t(`person.${r.author_was}`) }}</template>
            <span class="text-medium-emphasis"> · «{{ r.listing }}»</span>
          </v-list-item-title>
          <v-list-item-subtitle>{{ r.text || $t('deal.noText') }} · {{ formatDate(r.created_at, locale) }}</v-list-item-subtitle>
        </v-list-item>
      </v-list>
    </v-card>
  </template>
</template>

<style scoped>
/* The buttons go below rather than push the page wider than a phone. */
.who {
  flex-basis: 220px;
  min-width: 0;
}
</style>
