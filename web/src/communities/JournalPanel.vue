<script setup lang="ts">
import { mdiAlertOctagonOutline, mdiShieldCheckOutline } from '@mdi/js'
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Community, Journal, JournalEntry } from '../api/types'
import { formatDate, formatDateTime } from '../format'
import { moderationApi } from '../moderation/api'
import { useAuthStore } from '../stores/auth'
import LoadError from '../components/LoadError.vue'

// The community's moderation journal (DESIGN "Transparency without personal
// data"): what moderators did and why, about whom only in numbers.
const props = defineProps<{ community: Community }>()
const { t, locale } = useI18n()
const auth = useAuthStore()
const api = moderationApi(auth.api)

const journal = ref<Journal | null>(null)
const failed = ref(false)

async function load() {
  failed.value = false
  try {
    journal.value = await api.journal(props.community.id)
  } catch {
    failed.value = true
  }
}
onMounted(load)
watch(() => props.community.id, load)

const colors: Record<JournalEntry['action'], string> = {
  listing_hidden: 'error',
  member_suspended: 'error',
  member_reinstated: 'success',
  member_warned: 'warning',
  member_banned: 'error',
  member_unbanned: 'success',
  report_dismissed: 'grey',
}

function target(e: JournalEntry): string {
  const deals = e.target.deals ? t('trust.dealsShort', e.target.deals) : t('trust.noDealsShort')
  const withRating = e.target.rating !== null ? `${deals}, ${t('journal.rating', { rating: e.target.rating })}` : deals
  return t(`journal.target.${e.target.kind}`, { deals: withRating, since: formatDate(e.target.since, locale.value) })
}
</script>

<template>
  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!journal" indeterminate color="primary" />

  <v-card v-else :title="$t('journal.title')" data-testid="journal">
    <v-card-text class="pt-0">
      <p class="text-body-medium text-medium-emphasis mb-3">{{ $t('journal.intro') }}</p>
      <v-alert
        :type="journal.verified ? 'success' : 'error'"
        variant="tonal"
        density="compact"
        :icon="journal.verified ? mdiShieldCheckOutline : mdiAlertOctagonOutline"
        data-testid="journal-verified"
      >
        {{ $t(journal.verified ? 'journal.verified' : 'journal.broken') }}
      </v-alert>
    </v-card-text>
    <v-empty-state v-if="!journal.entries.length" :title="$t('journal.empty')" size="small" />
    <v-list v-else lines="three" data-testid="journal-entries">
      <v-list-item v-for="e in journal.entries" :key="e.id">
        <div class="d-flex align-center flex-wrap ga-2 mb-1">
          <v-chip size="small" variant="tonal" :color="colors[e.action]">{{ $t(`journal.action.${e.action}`) }}</v-chip>
          <span class="text-body-small text-medium-emphasis">{{ formatDateTime(e.created_at, locale) }}</span>
        </div>
        <div class="text-body-medium">
          {{ target(e) }}<template v-if="e.target.invitees">, {{ $t('journal.invitees', e.target.invitees) }}</template>
        </div>
        <div class="text-body-medium mt-1" :class="e.reason ? '' : 'text-medium-emphasis'">«{{ e.reason || $t('journal.noReason') }}»</div>
      </v-list-item>
    </v-list>
  </v-card>
</template>
