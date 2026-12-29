<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { openTelegram } from '../telegram/miniapp'
import { botLink } from '../telegram/startapp'
import { type Backup, backupsApi } from './api'

// May a backup server read my data? Asked on every tab until answered; on the
// backup tab the answer can be changed.
const props = defineProps<{ communityId: number; always: boolean }>()
const { t } = useI18n()
const ui = useUiStore()
const api = backupsApi(useAuthStore().api)

const backups = ref<Backup[]>([])
const busy = ref(false)
const justAllowed = ref<number[]>([])
const shown = computed(() => backups.value.filter((b) => b.consent === undefined || props.always || justAllowed.value.includes(b.id)))

async function load() {
  try {
    backups.value = (await api.list(props.communityId)).filter((b) => b.status === 'connected' && b.server)
  } catch {
    backups.value = [] // asked again next time
  }
}
onMounted(load)
watch(() => props.communityId, load)

async function answer(b: Backup, allow: boolean) {
  busy.value = true
  try {
    await api.consent(b.id, allow)
    justAllowed.value = justAllowed.value.filter((id) => id !== b.id)
    if (allow && b.server?.bot) justAllowed.value.push(b.id)
    b.consent = allow
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}

function openBot(e: MouseEvent, bot: string) {
  if (openTelegram(botLink(bot, 'backup'))) e.preventDefault()
}
</script>

<template>
  <v-alert v-for="b in shown" :key="b.id" :type="b.consent ? 'success' : 'info'" variant="tonal" class="mb-4" data-testid="consent">
    <template v-if="b.consent === undefined">
      <p class="font-weight-medium">{{ $t('consent.title', { server: b.server?.name }) }}</p>
      <p>{{ $t('consent.what') }}</p>
      <p>{{ $t('consent.risk') }}</p>
    </template>
    <p v-else>{{ $t(b.consent ? 'consent.allowed' : 'consent.refused', { server: b.server?.name }) }}</p>
    <p v-if="b.consent && b.server?.bot" class="mt-2">{{ $t('consent.bot') }}</p>
    <div class="d-flex flex-wrap ga-2 mt-3">
      <v-btn v-if="b.consent && b.server?.bot" color="primary" variant="flat" size="small" :href="botLink(b.server.bot, 'backup')" target="_blank" rel="noopener" data-testid="consent-bot" @click="openBot($event, b.server.bot)">
        {{ $t('consent.openBot') }}
      </v-btn>
      <v-btn v-if="!b.consent" color="primary" variant="flat" size="small" :loading="busy" data-testid="consent-allow" @click="answer(b, true)">{{ $t('consent.allow') }}</v-btn>
      <v-btn v-if="b.consent !== false" variant="outlined" size="small" :loading="busy" data-testid="consent-refuse" @click="answer(b, false)">{{ $t(b.consent ? 'consent.withdraw' : 'consent.refuse') }}</v-btn>
    </div>
    <p v-if="b.consent" class="text-body-medium mt-2">{{ $t('consent.withdrawHint') }}</p>
  </v-alert>
</template>
