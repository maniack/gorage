<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { track } from '../rum'

// The official Login Widget (DESIGN §5): a script from telegram.org renders
// an iframe button. It runs in redirect mode (data-auth-url): Telegram sends
// the browser back to authUrl with the signed user fields in the query.
// The callback mode (data-onauth) would need 'unsafe-eval' in the CSP: the
// widget turns the attribute into a function with eval. The widget works
// only on the domain set with /setdomain in @BotFather.
const props = defineProps<{ bot: string; authUrl: string }>()
const { locale } = useI18n()
const host = ref<HTMLElement | null>(null)

// What happens inside the widget is out of our sight; these are the traces it
// leaves outside. Clicking into an iframe takes the focus off the window.
const LOAD_TIMEOUT = 10_000
let settled = false
let timeout: ReturnType<typeof setTimeout> | undefined
function settle(name: string, attributes?: Record<string, string>) {
  if (settled) return
  settled = true
  clearTimeout(timeout)
  track(name, attributes)
}
function onBlur() {
  if (document.activeElement?.tagName === 'IFRAME' && host.value?.contains(document.activeElement)) track('signin_widget_opened')
}

onBeforeUnmount(() => {
  settled = true
  clearTimeout(timeout)
  window.removeEventListener('blur', onBlur)
})

onMounted(() => {
  window.addEventListener('blur', onBlur)
  timeout = setTimeout(() => settle('signin_widget_failed', { reason: 'timeout' }), LOAD_TIMEOUT)
  const s = document.createElement('script')
  s.async = true
  s.src = 'https://telegram.org/js/telegram-widget.js?22'
  s.dataset.telegramLogin = props.bot
  s.dataset.size = 'large'
  s.dataset.radius = '8'
  s.dataset.lang = locale.value
  s.dataset.authUrl = props.authUrl
  s.onerror = () => settle('signin_widget_failed', { reason: 'script' })
  // The script has just put its iframe next to itself.
  s.onload = () => host.value?.querySelector('iframe')?.addEventListener('load', () => settle('signin_widget_loaded'))
  host.value?.appendChild(s)
})
</script>

<template>
  <div ref="host" class="d-flex justify-center" data-testid="telegram-login" />
</template>
