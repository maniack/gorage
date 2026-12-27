<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatDateTime } from '../format'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { backupsApi, type Claim } from './api'

// Another server says that it leads the community, while this one is alive:
// only the owner's consent here makes it so.
const props = defineProps<{ communityId: number }>()
const emit = defineEmits<{ decided: [] }>()
const { t, locale } = useI18n()
const ui = useUiStore()
const api = backupsApi(useAuthStore().api)
const claim = ref<Claim | null>(null)
const busy = ref(false)

onMounted(async () => {
  claim.value = await api.claim(props.communityId).catch(() => null) // 404: nothing to decide
})

async function decide(accept: boolean) {
  busy.value = true
  try {
    await api.decideClaim(props.communityId, accept)
    claim.value = null
    emit('decided')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-alert v-if="claim" type="error" variant="tonal" class="mb-4" data-testid="lead-claim">
    <p class="font-weight-medium">{{ $t('claim.title', { server: claim.server.name }) }}</p>
    <p>{{ $t('claim.text', { by: claim.by, date: formatDateTime(claim.at, locale), url: claim.server.url }) }}</p>
    <p v-if="claim.owner_outdated" class="mt-2" data-testid="claim-owner-outdated">{{ $t('claim.ownerOutdated') }}</p>
    <div class="d-flex flex-wrap ga-2 mt-3">
      <v-btn color="error" variant="flat" :loading="busy" data-testid="claim-refuse" @click="decide(false)">{{ $t('claim.refuse') }}</v-btn>
      <v-btn variant="outlined" :loading="busy" data-testid="claim-accept" @click="decide(true)">{{ $t('claim.accept') }}</v-btn>
    </div>
  </v-alert>
</template>
