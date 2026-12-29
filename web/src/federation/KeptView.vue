<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ApiError } from '../api/client'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useConfigStore } from '../stores/config'
import { useUiStore } from '../stores/ui'
import { miniAppLaunch, openTelegram } from '../telegram/miniapp'
import { proofLink } from '../telegram/startapp'
import { backupsApi, type Kept } from './api'
import KeptMineCard from './KeptMineCard.vue'
import RescueCard from './RescueCard.vue'
import LoadError from '../components/LoadError.vue'

// Communities of mine that this server keeps for another one. Two actions
// here need Telegram's word that it was really me: the button reopens the app
// through a special link, and the launch that follows is the proof.
const { t, locale } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const ui = useUiStore()
const cfg = useConfigStore()
const api = backupsApi(auth.api)

const kept = ref<Kept[] | null>(null)
const failed = ref(false)
const busy = ref(false)
const launch = miniAppLaunch()
const bot = computed(() => cfg.config?.telegram_bot_username)

async function load() {
  failed.value = false
  try {
    kept.value = await api.kept()
  } catch {
    failed.value = true
  }
}
onMounted(() => {
  void cfg.load().catch(() => undefined)
  void load()
})

const proves = (param: string) => !!param && launch?.startParam === param

function reopen(e: MouseEvent, param: string) {
  if (bot.value && openTelegram(proofLink(bot.value, param))) e.preventDefault()
}

async function run(fn: () => Promise<unknown>) {
  busy.value = true
  try {
    await fn()
  } catch (e) {
    ui.notify(t(e instanceof ApiError && e.code === 'validation_failed' ? 'kept.stale' : 'errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
const lead = (k: Kept) =>
  run(async () => {
    const id = await api.lead(k.id, launch?.initData ?? '')
    ui.notify(t('kept.leadDone'))
    await router.replace({ name: 'community', params: { id } })
  })
const recover = (k: Kept) =>
  run(async () => {
    await api.recover(k.id, launch?.initData ?? '')
    await load()
  })
</script>

<template>
  <h1 class="text-headline-small mb-4">{{ $t('kept.title') }}</h1>
  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="!kept" indeterminate color="primary" />
  <v-empty-state v-else-if="!kept.length" :title="$t('kept.empty')" />
  <template v-for="k in kept ?? []" :key="k.id">
    <v-card class="mb-4" :title="k.community" data-testid="kept">
      <!-- The community still lives elsewhere. -->
      <template v-if="k.community_id === null">
        <v-card-text>
          <p>
            {{ $t('kept.livesOn') }}
            <a :href="(k.moved_to ?? k.server).url" target="_blank" rel="noopener noreferrer">{{ (k.moved_to ?? k.server).name }}</a>.
            {{ k.copied_at ? $t('kept.copyFrom', { date: formatDateTime(k.copied_at, locale) }) : $t('backups.notCopied') }}
          </p>
          <template v-if="k.can_lead">
            <v-alert v-if="proves(k.lead_param)" type="warning" variant="tonal" class="mt-4" data-testid="lead-confirm">
              <p class="mb-2">{{ $t('kept.leadConfirm', { community: k.community }) }}</p>
              <v-btn color="primary" variant="flat" :loading="busy" data-testid="lead-now" @click="lead(k)">{{ $t('kept.leadNow') }}</v-btn>
            </v-alert>
            <template v-else>
              <p class="mt-4 mb-2 text-body-medium">{{ $t('kept.leadHint') }}</p>
              <v-btn v-if="bot" color="primary" variant="tonal" :href="proofLink(bot, k.lead_param)" data-testid="lead" @click="reopen($event, k.lead_param)">{{ $t('kept.lead') }}</v-btn>
            </template>
          </template>
        </v-card-text>
        <KeptMineCard v-if="k.allowed" :id="k.id" />
      </template>

      <!-- This server leads it now. -->
      <template v-else>
        <v-card-text>
          <p class="mb-4">{{ $t('kept.leadsHere') }} <router-link :to="{ name: 'community', params: { id: k.community_id } }">{{ $t('kept.openCommunity') }}</router-link></p>
          <v-alert v-if="k.recovery === 'done'" type="success" variant="tonal">{{ $t('kept.recovered') }}</v-alert>
          <v-alert v-else-if="k.recovery === 'requested'" type="info" variant="tonal" data-testid="recovery-waiting">{{ $t('kept.waiting') }}</v-alert>
          <template v-else>
            <v-alert v-if="k.recovery === 'refused'" type="warning" variant="tonal" class="mb-4">{{ $t('kept.refused') }}</v-alert>
            <v-alert v-if="proves(k.recover_param)" type="warning" variant="tonal" data-testid="recover-confirm">
              <p class="mb-2">{{ $t('kept.recoverConfirm') }}</p>
              <v-btn color="primary" variant="flat" :loading="busy" data-testid="recover-now" @click="recover(k)">{{ $t('kept.recoverNow') }}</v-btn>
            </v-alert>
            <template v-else>
              <p class="mb-2 text-body-medium">{{ $t('kept.recoverHint') }}</p>
              <v-btn v-if="bot" color="primary" variant="tonal" :href="proofLink(bot, k.recover_param)" data-testid="recover" @click="reopen($event, k.recover_param)">{{ $t('kept.recover') }}</v-btn>
            </template>
          </template>
        </v-card-text>
      </template>
    </v-card>
    <RescueCard v-if="k.community_id !== null && (k.role === 'owner' || k.rescuer)" :id="k.id" />
  </template>
</template>
