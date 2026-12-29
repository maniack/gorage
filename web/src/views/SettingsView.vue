<script setup lang="ts">
import { mdiMonitor, mdiWeatherNight, mdiWhiteBalanceSunny } from '@mdi/js'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import CurrencySelect from '../components/CurrencySelect.vue'
import UserAvatar from '../components/UserAvatar.vue'
import DeletionRequests from '../moderation/DeletionRequests.vue'
import WarningsCard from '../moderation/WarningsCard.vue'
import MyData from './MyData.vue'
import ServerBackups from '../federation/ServerBackups.vue'
import { LOCALES, type Locale } from '../i18n'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { type Theme, useUiStore } from '../stores/ui'
import { openTelegram } from '../telegram/miniapp'
import { botLink } from '../telegram/startapp'

const auth = useAuthStore()
const ui = useUiStore()
const { t } = useI18n()
const names: Record<Locale, string> = { ru: 'Русский', en: 'English' }
const themeIcons: Record<Theme, string> = { system: mdiMonitor, light: mdiWhiteBalanceSunny, dark: mdiWeatherNight }
const failed = ref('')
const cfg = useConfigStore()
void cfg.load().catch(() => undefined)
const startLink = computed(() => (cfg.config?.telegram_bot_username ? botLink(cfg.config.telegram_bot_username) : null))
function openBot(e: MouseEvent) {
  if (startLink.value && openTelegram(startLink.value)) e.preventDefault()
}

async function patch(p: Parameters<typeof auth.updateMe>[0], message = t('errors.generic')) {
  failed.value = ''
  try {
    await auth.updateMe(p)
    ui.notify(t('settings.saved'))
  } catch {
    failed.value = message
  }
}

const language = computed({
  get: () => auth.me?.language,
  set: (v) => {
    if (v && v !== auth.me?.language) void patch({ language: v })
  },
})

// The name is saved explicitly (button or Enter), not on every keystroke.
const name = ref(auth.me?.display_name ?? '')
watch(
  () => auth.me?.display_name,
  (v) => (name.value = v ?? ''),
)
const nameRule = (v: string) => (v.trim().length >= 1 && v.trim().length <= 40) || t('settings.nameRequired')
const nameChanged = computed(() => name.value.trim() !== auth.me?.display_name && nameRule(name.value) === true)
function saveName() {
  if (nameChanged.value) void patch({ display_name: name.value.trim().replace(/\s+/g, ' ') })
}

const savingAvatar = ref(false)
async function setAvatar(on: boolean | null) {
  savingAvatar.value = true
  try {
    await patch({ avatar_consent: !!on }, t('settings.avatarFailed'))
    // The photo may have disappeared since the page was opened: show what the
    // server knows now instead of a switch that keeps failing.
    if (failed.value) await auth.refreshMe().catch(() => undefined)
  } finally {
    savingAvatar.value = false
  }
}

const currency = computed({
  get: () => auth.me?.preferred_currency ?? null,
  set: (v) => {
    if (v && v !== auth.me?.preferred_currency) void patch({ preferred_currency: v })
  },
})
</script>

<template>
  <h1 class="text-headline-small mb-4">{{ $t('nav.settings') }}</h1>
  <v-alert v-if="failed" type="error" variant="tonal" class="mb-4">{{ failed }}</v-alert>

  <v-card class="mb-4" :title="$t('settings.account')">
    <v-list-item v-if="auth.me" class="pb-4" data-testid="account">
      <template #prepend>
        <UserAvatar :name="auth.me.display_name" :url="auth.me.avatar_url" size="56" class="mr-2" />
      </template>
      <v-list-item-title class="font-weight-medium" data-testid="account-name">{{ auth.me.display_name }}</v-list-item-title>
      <v-list-item-subtitle>{{ auth.me.tg_username ? '@' + auth.me.tg_username : 'id ' + auth.me.tg_id }}</v-list-item-subtitle>
      <template v-if="auth.me.is_admin" #append>
        <v-chip size="small" color="primary" variant="tonal">{{ $t('settings.admin') }}</v-chip>
      </template>
    </v-list-item>
    <v-card-text v-if="auth.me" class="pt-0">
      <v-row align="center" class="mb-2">
        <v-col cols="12" sm="5">
          <div class="font-weight-medium">{{ $t('settings.displayName') }}</div>
          <div class="text-body-medium text-medium-emphasis">{{ $t('settings.displayNameHint') }}</div>
        </v-col>
        <v-col cols="12" sm="7">
          <v-text-field
            v-model="name"
            :rules="[nameRule]"
            maxlength="40"
            counter
            density="comfortable"
            variant="outlined"
            hide-details="auto"
            data-testid="display-name"
            @keydown.enter.prevent="saveName"
          >
            <template #append-inner>
              <v-btn v-if="nameChanged" size="small" color="primary" variant="flat" data-testid="save-name" @click="saveName">{{ $t('common.save') }}</v-btn>
            </template>
          </v-text-field>
        </v-col>
      </v-row>
      <v-divider class="mb-4" />
      <v-row align="center">
        <v-col cols="12" sm="5">
          <div class="font-weight-medium">{{ $t('settings.avatar') }}</div>
          <div class="text-body-medium text-medium-emphasis">
            {{ auth.me.has_telegram_photo || auth.me.avatar_consent ? $t('settings.avatarHint') : $t('settings.noTelegramPhoto') }}
          </div>
        </v-col>
        <v-col cols="12" sm="7">
          <v-switch
            :model-value="auth.me.avatar_consent"
            :disabled="!auth.me.has_telegram_photo && !auth.me.avatar_consent"
            :loading="savingAvatar"
            color="primary"
            hide-details
            inset
            data-testid="avatar-consent"
            @update:model-value="setAvatar"
          />
        </v-col>
      </v-row>
    </v-card-text>
  </v-card>

  <v-card :title="$t('settings.preferences')">
    <v-card-text>
      <v-row align="center" class="mb-2">
        <v-col cols="12" sm="5">
          <div class="font-weight-medium">{{ $t('settings.language') }}</div>
          <div class="text-body-medium text-medium-emphasis">{{ $t('settings.languageHint') }}</div>
        </v-col>
        <v-col cols="12" sm="7">
          <v-btn-toggle v-model="language" mandatory divided variant="outlined" color="primary" density="comfortable" data-testid="language">
            <v-btn v-for="l in LOCALES" :key="l" :value="l" :data-testid="'language-' + l">{{ names[l] }}</v-btn>
          </v-btn-toggle>
        </v-col>
      </v-row>
      <v-divider class="mb-4" />
      <v-row align="center" class="mb-2">
        <v-col cols="12" sm="5">
          <div class="font-weight-medium">{{ $t('settings.currency') }}</div>
          <div class="text-body-medium text-medium-emphasis">{{ $t('settings.currencyHint') }}</div>
        </v-col>
        <v-col cols="12" sm="7">
          <CurrencySelect v-model="currency" :label="''" />
        </v-col>
      </v-row>
      <v-divider class="mb-4" />
      <v-row align="center">
        <v-col cols="12" sm="5">
          <div class="font-weight-medium">{{ $t('settings.theme') }}</div>
          <div class="text-body-medium text-medium-emphasis">{{ $t('settings.themeHint') }}</div>
        </v-col>
        <v-col cols="12" sm="7">
          <v-btn-toggle v-model="ui.theme" mandatory divided variant="outlined" color="primary" density="comfortable" class="themes" data-testid="theme">
            <v-btn v-for="(icon, t) in themeIcons" :key="t" :value="t" :prepend-icon="icon" :data-testid="'theme-' + t">
              {{ $t(`settings.themes.${t}`) }}
            </v-btn>
          </v-btn-toggle>
        </v-col>
      </v-row>
    </v-card-text>
  </v-card>

  <v-card v-if="startLink && auth.me" class="mt-4" :title="$t('settings.notifications')" data-testid="notifications-card">
    <v-card-text>
      <div v-if="auth.me.bot_started" class="text-body-medium" data-testid="bot-on">{{ $t('settings.botOn') }}</div>
      <template v-else>
        <div class="text-body-medium mb-3" data-testid="bot-off">{{ $t('telegram.bannerText') }}</div>
        <v-btn :href="startLink" target="_blank" rel="noopener" color="primary" variant="tonal" data-testid="settings-start-bot" @click="openBot">
          {{ $t('telegram.startBot') }}
        </v-btn>
      </template>
    </v-card-text>
  </v-card>
  <WarningsCard v-if="auth.me" own :user-id="auth.me.id" />
  <MyData />
  <DeletionRequests v-if="auth.me?.is_admin" />
  <ServerBackups v-if="auth.me?.is_admin && cfg.config?.federation" />
</template>

<style scoped>
/* The three labels fit a phone only without the icons. */
@media (max-width: 599px) {
  .themes :deep(.v-btn__prepend) {
    display: none;
  }
}
</style>
