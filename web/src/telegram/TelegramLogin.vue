<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'

// The official Login Widget (DESIGN §5): a script from telegram.org renders
// an iframe button. It runs in redirect mode (data-auth-url): Telegram sends
// the browser back to authUrl with the signed user fields in the query.
// The callback mode (data-onauth) would need 'unsafe-eval' in the CSP: the
// widget turns the attribute into a function with eval. The widget works
// only on the domain set with /setdomain in @BotFather.
const props = defineProps<{ bot: string; authUrl: string }>()
const { locale } = useI18n()
const host = ref<HTMLElement | null>(null)

onMounted(() => {
  const s = document.createElement('script')
  s.async = true
  s.src = 'https://telegram.org/js/telegram-widget.js?22'
  s.dataset.telegramLogin = props.bot
  s.dataset.size = 'large'
  s.dataset.radius = '8'
  s.dataset.lang = locale.value
  s.dataset.authUrl = props.authUrl
  host.value?.appendChild(s)
})
</script>

<template>
  <div ref="host" class="d-flex justify-center" data-testid="telegram-login" />
</template>
