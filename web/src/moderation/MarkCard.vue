<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import type { Mark } from '../api/types'
import ExperiencedBadge from '../components/ExperiencedBadge.vue'
import { useAuthStore } from '../stores/auth'
import { moderationApi } from './api'

// For the administrator, who has to answer when somebody asks about the mark.
const props = defineProps<{ userId: number }>()
const api = moderationApi(useAuthStore().api)
const REASONS = ['deals', 'met', 'good_reviews', 'time', 'invitees', 'bad_reviews', 'cancelled', 'hidden', 'warnings', 'bad_invitees']
const mark = ref<Mark | null>(null)
async function load() {
  // Not essential to the page around it: a failure only hides the card.
  mark.value = await api.mark(props.userId).catch(() => null)
}
onMounted(load)
watch(() => props.userId, load)
const signed = (v: number) => (v > 0 ? '+' : '−') + Math.abs(v)
</script>

<template>
  <v-card v-if="mark" class="my-4" :title="$t('mark.title')" data-testid="mark">
    <v-card-text>
      <p v-if="mark.opted_out" data-testid="mark-opted-out">{{ $t('mark.optedOut') }}</p>
      <template v-else>
        <ExperiencedBadge v-if="mark.marked" class="mb-3" />
        <p v-else class="mb-3">{{ $t('mark.none') }}</p>
        <table class="points">
          <tbody>
            <template v-for="r in REASONS" :key="r">
              <tr v-if="mark.points[r]">
                <td>{{ $t(`mark.reason.${r}`) }}</td>
                <td>{{ signed(mark.points[r]!) }}</td>
              </tr>
            </template>
            <tr class="font-weight-bold" data-testid="mark-total">
              <td>{{ $t('mark.total', { threshold: mark.threshold }) }}</td>
              <td>{{ mark.total }}</td>
            </tr>
          </tbody>
        </table>
      </template>
      <p class="text-body-small text-medium-emphasis mt-3">{{ $t('mark.hint') }}</p>
    </v-card-text>
  </v-card>
</template>

<style scoped>
.points {
  width: 100%;
  max-width: 420px;
  border-collapse: collapse;
}
.points td {
  padding: 4px 0;
}
.points td:last-child {
  text-align: right;
  font-variant-numeric: tabular-nums;
}
</style>
