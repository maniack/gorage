<script setup lang="ts">
import { mdiMessageOutline } from '@mdi/js'
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import LoadError from '../components/LoadError.vue'
import UserAvatar from '../components/UserAvatar.vue'
import { formatShort } from '../format'
import { listingPrice } from '../listings/price'
import { useInboxStore } from '../stores/inbox'

const { t, locale } = useI18n()
const inbox = useInboxStore()
onMounted(() => void inbox.refresh())
</script>

<template>
  <h1 class="text-headline-small mb-4">{{ $t('nav.messages') }}</h1>
  <LoadError v-if="inbox.items === null && inbox.failed" @retry="inbox.refresh" />
  <v-progress-linear v-else-if="inbox.items === null" indeterminate color="primary" />
  <v-empty-state v-else-if="inbox.items.length === 0" :icon="mdiMessageOutline" :title="$t('chat.emptyTitle')" :text="$t('chat.emptyText')" />
  <v-card v-else>
    <v-list lines="two" data-testid="conversations">
      <v-list-item v-for="c in inbox.items" :key="c.id" :to="{ name: 'conversation', params: { id: c.id } }" data-testid="conversation-item">
        <template #prepend>
          <v-avatar rounded="lg" size="48" class="mr-1" color="primary" variant="tonal">
            <v-img v-if="c.listing.cover_url" :src="c.listing.cover_url" cover />
          </v-avatar>
        </template>
        <v-list-item-title class="d-flex flex-wrap align-center column-gap">
          <span class="text-truncate" :class="{ 'font-weight-bold': c.unread > 0 }">{{ c.listing.title }}</span>
          <span class="text-body-small text-medium-emphasis text-no-wrap">{{ listingPrice(c.listing, locale, t('price.free')) }}</span>
        </v-list-item-title>
        <v-list-item-subtitle class="last">
          <UserAvatar :name="c.counterpart.display_name" :url="c.counterpart.avatar_url" size="18" class="mr-1" />
          <template v-if="c.counterpart.display_name">
            <span class="font-weight-medium">{{ c.counterpart.display_name }}</span>
            ({{ $t(`chat.role.${c.role === 'buyer' ? 'seller' : 'buyer'}`) }}):
          </template>
          <span v-else class="font-weight-medium mr-1">{{ $t(`person.${c.role === 'buyer' ? 'seller' : 'buyer'}`) }}:</span>
          <template v-if="c.last_message.mine">{{ $t('chat.you') }}: </template>
          <template v-if="c.last_message.offer_amount">{{ $t('chat.offerShort') }} · </template>{{ c.last_message.body }}
        </v-list-item-subtitle>
        <template #append>
          <div class="d-flex flex-column align-end ga-1 ml-2">
            <span class="text-body-small text-medium-emphasis">{{ formatShort(c.last_message_at, locale) }}</span>
            <v-badge v-if="c.unread" :content="c.unread" color="primary" inline data-testid="unread-badge" />
          </div>
        </template>
      </v-list-item>
    </v-list>
  </v-card>
</template>

<style scoped>
/* The price moves below a long title instead of squeezing it. */
.column-gap {
  column-gap: 8px;
}
.last {
  -webkit-line-clamp: 2;
}
</style>
