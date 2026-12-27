<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useAuthStore } from '../stores/auth'
import { backupsApi, type KeptMine } from './api'

// What I allowed this server to read, while nobody has switched yet: enough
// to finish a deal in Telegram.
const props = defineProps<{ id: number }>()
const mine = ref<KeptMine | null>(null)
const api = backupsApi(useAuthStore().api)
onMounted(async () => {
  mine.value = await api.mine(props.id).catch(() => null)
})
</script>

<template>
  <v-list v-if="mine && (mine.deals.length || mine.listings.length)" lines="two" data-testid="kept-mine">
    <template v-if="mine.deals.length">
      <v-list-subheader>{{ $t('kept.myDeals') }}</v-list-subheader>
      <v-list-item v-for="(d, i) in mine.deals" :key="'d' + i" :title="d.title">
        <v-list-item-subtitle>
          {{ $t(`deal.status.${d.status}`) }} ·
          <a v-if="d.counterpart?.tg_username" :href="`https://t.me/${d.counterpart.tg_username}`" target="_blank" rel="noopener noreferrer">{{ d.counterpart.display_name }}</a>
          <template v-else>{{ d.counterpart?.display_name ?? $t('kept.somebody') }}</template>
        </v-list-item-subtitle>
      </v-list-item>
    </template>
    <template v-if="mine.listings.length">
      <v-list-subheader>{{ $t('kept.myListings') }}</v-list-subheader>
      <v-list-item v-for="(l, i) in mine.listings" :key="'l' + i" :title="l.title" :subtitle="$t(`listingStatus.${l.status}`)" />
    </template>
  </v-list>
</template>
