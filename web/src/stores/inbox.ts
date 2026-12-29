import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import type { Conversation } from '../api/types'
import { conversationsApi } from '../conversations/api'
import { useAuthStore } from './auth'

// The caller's conversations and the unread badge, refreshed on live events.
export const useInboxStore = defineStore('inbox', () => {
  const api = conversationsApi(useAuthStore().api)
  const items = ref<Conversation[] | null>(null)
  // The last load failed; items keep what was loaded before.
  const failed = ref(false)
  const unread = computed(() => (items.value ?? []).reduce((n, c) => n + c.unread, 0))
  let loading: Promise<void> | null = null

  function refresh(): Promise<void> {
    loading ??= api
      .list()
      .then((list) => {
        items.value = list
        failed.value = false
      })
      .catch(() => {
        failed.value = true
      })
      .finally(() => {
        loading = null
      })
    return loading
  }

  function clear() {
    items.value = null
    failed.value = false
  }

  return { items, failed, unread, refresh, clear }
})
