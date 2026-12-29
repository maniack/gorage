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
    <v-card-text>
      <dl class="facts">
        <div>
          <dt class="text-body-small text-medium-emphasis">{{ t('privacy.admin') }}</dt>
          <dd>{{ cfg.config.admin_name || t('privacy.unnamed') }}</dd>
        </div>
        <div>
          <dt class="text-body-small text-medium-emphasis">{{ t('privacy.contact') }}</dt>
          <dd>
            <a v-if="contact" :href="href" target="_blank" rel="noopener noreferrer" data-testid="admin-contact">{{ contact }}</a>
            <template v-else>{{ t('privacy.noContact') }}</template>
          </dd>
        </div>
        <div v-if="cfg.config.chat_retention_days">
          <dt class="text-body-small text-medium-emphasis">{{ t('privacy.chats') }}</dt>
          <dd>{{ t('privacy.days', cfg.config.chat_retention_days) }}</dd>
        </div>
        <div v-if="cfg.config.ban_retention_days">
          <dt class="text-body-small text-medium-emphasis">{{ t('privacy.bans') }}</dt>
          <dd>{{ t('privacy.days', cfg.config.ban_retention_days) }}</dd>
        </div>
      </dl>
    </v-card-text>
  </v-card>
</template>
