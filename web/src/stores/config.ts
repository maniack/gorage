import { defineStore } from 'pinia'
import { ref } from 'vue'
import { createApiClient } from '../api/client'
import type { PublicConfig } from '../api/types'

// Public instance settings (GET /api/v1/config), loaded once per page.
export const useConfigStore = defineStore('config', () => {
  const config = ref<PublicConfig | null>(null)
  const api = createApiClient(() => null)
  let loading: Promise<PublicConfig> | null = null

  function load(): Promise<PublicConfig> {
    loading ??= api
      .get<PublicConfig>('/config')
      .then((c) => (config.value = c))
      .catch((e: unknown) => {
        loading = null
        throw e
      })
    return loading
  }

  return { config, load }
})
