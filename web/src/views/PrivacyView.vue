<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import en from '../../../docs/privacy/en.md'
import ru from '../../../docs/privacy/ru.md'
import type { Locale } from '../i18n'
import ServerFacts from './ServerFacts.vue'

// The policy lives in docs/privacy, one file per language; the build turns it
// into HTML (vite.config.ts). It is our own text, hence v-html.
const texts: Record<Locale, string> = { ru, en }
const { locale } = useI18n()
const html = computed(() => texts[locale.value as Locale])
</script>

<template>
  <ServerFacts />
  <v-card>
    <!-- eslint-disable-next-line vue/no-v-html -->
    <article class="policy pa-4 pa-sm-6" data-testid="privacy" v-html="html" />
  </v-card>
</template>

<style scoped>
.policy {
  line-height: 1.55;
}
.policy :deep(h1) {
  font-size: 1.5rem;
  line-height: 1.3;
  margin-bottom: 8px;
}
.policy :deep(h2) {
  font-size: 1.15rem;
  line-height: 1.3;
  margin: 28px 0 8px;
}
.policy :deep(p),
.policy :deep(ul),
.policy :deep(table) {
  margin-bottom: 12px;
}
.policy :deep(ul) {
  padding-left: 20px;
}
.policy :deep(li) {
  margin-bottom: 4px;
}
.policy :deep(table) {
  width: 100%;
  border-collapse: collapse;
}
.policy :deep(th),
.policy :deep(td) {
  padding: 8px 12px 8px 0;
  text-align: left;
  vertical-align: top;
  border-bottom: 1px solid rgba(var(--v-border-color), var(--v-border-opacity));
}
.policy :deep(td:first-child) {
  width: 34%;
  font-weight: 500;
}
</style>
