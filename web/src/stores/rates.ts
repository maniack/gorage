import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import type { FxRates } from '../api/types'
import { useAuthStore } from './auth'

// The server drops rates older than 3 days; a page left open must do the same.
const MAX_AGE_MS = 3 * 24 * 60 * 60 * 1000
const RELOAD_MS = 60 * 60 * 1000

// Exchange rates for the user's preferred currency. Estimates are a
// convenience: when rates are missing, prices are shown without them.
export const useRatesStore = defineStore('rates', () => {
  const auth = useAuthStore()
  const rates = ref<FxRates | null>(null)
  const currency = computed(() => (auth.signedIn ? (auth.me?.preferred_currency ?? null) : null))
  let loadedAt = 0

  async function load() {
    const base = currency.value
    if (!base) {
      rates.value = null
      return
    }
    loadedAt = Date.now()
    try {
      const r = await auth.api.get<FxRates>('/fx/rates?base=' + base)
      if (currency.value === base) rates.value = r
    } catch {
      loadedAt = 0 // try again on the next occasion
    }
  }

  // Called on navigation: keeps a long-lived tab reasonably fresh.
  function refresh() {
    if (Date.now() - loadedAt > RELOAD_MS) void load()
  }

  watch(currency, () => {
    rates.value = null
    void load()
  }, { immediate: true })

  // convert returns the amount in the preferred currency, or null if there
  // is nothing to show. Floats are fine here: the result is only ever
  // displayed, rounded and marked as approximate.
  function convert(amount: string | null | undefined, from: string | null | undefined): { amount: number; currency: string } | null {
    const r = rates.value
    if (!r || !amount || !from || from === r.base || !r.as_of) return null
    if (Date.now() - Date.parse(r.as_of) > MAX_AGE_MS) return null
    const rate = Number(r.rates[from])
    const value = Number(amount) / rate
    return Number.isFinite(value) && rate > 0 ? { amount: value, currency: r.base } : null
  }

  const available = computed(() => Object.keys(rates.value?.rates ?? {}).length > 0)

  return { rates, available, convert, refresh }
})
