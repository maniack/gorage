<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import CurrencySelect from '../components/CurrencySelect.vue'
import { safeRedirect } from '../router-utils'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const currency = ref<string | null>(null)
const busy = ref(false)
const failed = ref(false)

async function save() {
  if (!currency.value) return
  busy.value = true
  failed.value = false
  try {
    await auth.updateMe({ preferred_currency: currency.value })
    await router.replace(safeRedirect(route.query.redirect))
  } catch {
    failed.value = true
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-card class="mx-auto" max-width="480">
    <v-card-item>
      <v-card-title class="text-headline-small text-wrap" data-testid="welcome-title">{{ $t('welcome.title', { name: auth.me?.display_name }) }}</v-card-title>
    </v-card-item>
    <v-form @submit.prevent="save">
      <v-card-text>
        <p class="mb-4">{{ $t('welcome.text') }}</p>
        <CurrencySelect v-model="currency" />
        <v-alert v-if="failed" type="error" variant="tonal" class="mt-4">{{ $t('errors.generic') }}</v-alert>
        <p class="text-body-small mt-4"><router-link :to="{ name: 'privacy' }" class="text-medium-emphasis" data-testid="privacy-link">{{ $t('nav.privacy') }}</router-link></p>
      </v-card-text>
      <v-card-actions class="px-4 pb-4">
        <v-btn type="submit" color="primary" variant="flat" size="large" block :disabled="!currency" :loading="busy" data-testid="welcome-continue">
          {{ $t('welcome.continue') }}
        </v-btn>
      </v-card-actions>
    </v-form>
  </v-card>
</template>
