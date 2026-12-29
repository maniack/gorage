<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useConfigStore } from '../stores/config'

// What the policy text cannot know: it is the same for every server.
const { t } = useI18n()
const cfg = useConfigStore()
void cfg.load().catch(() => undefined)
const contact = computed(() => cfg.config?.admin_contact ?? '')
const href = computed(() => (contact.value.startsWith('https://') ? contact.value : `mailto:${contact.value}`))
</script>

<template>
  <v-card v-if="cfg.config" class="mb-4" :title="t('privacy.server')" data-testid="server-facts">
    <v-list density="compact" class="pb-3">
      <v-list-item :title="cfg.config.admin_name || t('privacy.unnamed')" :subtitle="t('privacy.admin')" />
      <v-list-item :subtitle="t('privacy.contact')">
        <template #title>
          <a v-if="contact" :href="href" target="_blank" rel="noopener noreferrer" data-testid="admin-contact">{{ contact }}</a>
          <template v-else>{{ t('privacy.noContact') }}</template>
        </template>
      </v-list-item>
      <v-list-item v-if="cfg.config.chat_retention_days" :title="t('privacy.days', cfg.config.chat_retention_days)" :subtitle="t('privacy.chats')" />
      <v-list-item v-if="cfg.config.ban_retention_days" :title="t('privacy.days', cfg.config.ban_retention_days)" :subtitle="t('privacy.bans')" />
    </v-list>
  </v-card>
</template>

<style scoped>
/* The explanations are the point here: never cut them. */
:deep(.v-list-item-subtitle) {
  -webkit-line-clamp: unset;
  white-space: normal;
}
</style>
