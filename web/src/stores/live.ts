import { defineStore } from 'pinia'
import { ref } from 'vue'
import { API_BASE } from '../api/client'
import { readEvents, type SSEvent } from '../live/sse'

type Listener = (data: unknown) => void

// One live connection per tab to GET /events, reconnecting with backoff
// while signed in. Views subscribe to event types with on(). Events sent while
// the connection was down are lost, so its return is announced as RECONNECTED:
// whoever shows live data reloads it then.
export const RECONNECTED = 'gorage:reconnected'

export const useLiveStore = defineStore('live', () => {
  const connected = ref(false)
  const listeners = new Map<string, Set<Listener>>()
  let abort: AbortController | null = null
  let token: string | null = null
  let retry = 1000

  function on(type: string, fn: Listener): () => void {
    if (!listeners.has(type)) listeners.set(type, new Set())
    listeners.get(type)!.add(fn)
    return () => listeners.get(type)?.delete(fn)
  }

  function dispatch(e: SSEvent) {
    let data: unknown = e.data
    try {
      data = JSON.parse(e.data)
    } catch {
      // not JSON: pass the raw string
    }
    listeners.get(e.event)?.forEach((fn) => fn(data))
  }

  async function loop(ctrl: AbortController) {
    let interrupted = false
    while (!ctrl.signal.aborted && token) {
      try {
        const res = await fetch(API_BASE + '/events', { headers: { Authorization: `Bearer ${token}`, Accept: 'text/event-stream' }, signal: ctrl.signal })
        // 4xx will not fix itself: 401/403 are handled by the auth store, 404
        // means the server has no live events. Retry only network errors and 5xx.
        if (!res.ok && res.status < 500) return
        if (res.ok && res.body) {
          connected.value = true
          retry = 1000
          if (interrupted) dispatch({ event: RECONNECTED, data: 'null' })
          await readEvents(res.body, dispatch)
        }
      } catch {
        // network error or abort
      }
      connected.value = false
      interrupted = true
      if (ctrl.signal.aborted) return
      await new Promise((r) => setTimeout(r, retry))
      retry = Math.min(retry * 2, 30000)
    }
  }

  function start(t: string) {
    if (token === t && abort) return
    stop()
    token = t
    abort = new AbortController()
    void loop(abort)
  }

  function stop() {
    abort?.abort()
    abort = null
    token = null
    connected.value = false
  }

  return { connected, on, start, stop, dispatch }
})
