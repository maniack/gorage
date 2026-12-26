<script setup lang="ts">
import { ref, watch } from 'vue'
import type { Listing } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { listingsApi, type FeedQuery } from './api'
import ListingCard from './ListingCard.vue'

// A paged, infinitely scrolling grid for any feed query. Changing the query
// starts over from the first page.
const props = defineProps<{ query: FeedQuery }>()
const api = listingsApi(useAuthStore().api)

const items = ref<Listing[]>([])
const cursor = ref<string | null>(null)
const done = ref(false)
const failed = ref(false)
const generation = ref(0)

type Status = 'ok' | 'empty' | 'error' | 'loading'

async function load({ done: finish }: { done: (s: Status) => void }) {
  if (done.value) return finish(items.value.length ? 'empty' : 'empty')
  const gen = generation.value
  try {
    const page = await api.feed(props.query, cursor.value)
    if (gen !== generation.value) return finish('ok') // the query changed meanwhile
    items.value.push(...page.listings)
    cursor.value = page.next_cursor
    done.value = page.next_cursor === null
    finish(done.value ? 'empty' : 'ok')
  } catch {
    failed.value = true
    finish('error')
  }
}

const scrollKey = ref(0)
watch(
  () => JSON.stringify(props.query),
  () => {
    generation.value++
    items.value = []
    cursor.value = null
    done.value = false
    failed.value = false
    scrollKey.value++ // remount v-infinite-scroll so it loads again
  },
)

function setFavorite(l: Listing, on: boolean) {
  l.favorite = on
}
</script>

<template>
  <v-infinite-scroll :key="scrollKey" :items="items" empty-text="" class="overflow-visible" @load="load">
    <v-row dense data-testid="listing-grid">
      <v-col v-for="l in items" :key="l.id" cols="6" sm="4" md="3">
        <ListingCard :listing="l" @favorite="(on) => setFavorite(l, on)" />
      </v-col>
    </v-row>
    <template #empty>
      <slot v-if="items.length === 0" name="empty" />
    </template>
    <template #error="{ props: retry }">
      <v-btn variant="tonal" color="primary" v-bind="retry">{{ $t('listings.retry') }}</v-btn>
    </template>
  </v-infinite-scroll>
</template>
