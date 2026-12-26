import type { Router } from 'vue-router'

// A tab, and even more so a minimised Mini App, may live for days and keep
// running the release it was opened with. The entry script's name contains a
// content hash, so comparing it with the current index.html tells whether a
// newer build is out.

const CHECK_EVERY_MS = 60 * 1000
const RELOADED_KEY = 'gorage.reloadedAt'

// Screens without unfinished input: these may reload when the app returns to
// the foreground. Everywhere else the update waits for the next navigation.
const SAFE_ROUTES = new Set(['home', 'favorites', 'my-listings', 'conversations', 'settings', 'signin'])

export function entryScript(html: string): string | null {
  return /<script[^>]+src="(\/assets\/[^"]+\.js)"/.exec(html)?.[1] ?? null
}

export interface UpdateOptions {
  current?: string | null // the running entry script
  load?: (path: string) => void // full page load
}

// watchUpdates returns a function that removes its global listeners.
export function watchUpdates(router: Router, opts: UpdateOptions = {}): () => void {
  const current = opts.current !== undefined ? opts.current : entryScript(document.documentElement.innerHTML)
  if (!current) return () => undefined // the dev server has its own reloading
  const load = opts.load ?? ((path: string) => window.location.replace(path))
  let outdated = false
  let checkedAt = Date.now()

  // Never reload in a loop, whatever a cache in between serves.
  function reload(path: string): boolean {
    if (Date.now() - Number(sessionStorage.getItem(RELOADED_KEY) ?? 0) < CHECK_EVERY_MS) return false
    sessionStorage.setItem(RELOADED_KEY, String(Date.now()))
    load(path)
    return true
  }

  async function check() {
    if (outdated || Date.now() - checkedAt < CHECK_EVERY_MS) return
    checkedAt = Date.now()
    try {
      const r = await fetch('/', { cache: 'no-store' })
      const latest = r.ok ? entryScript(await r.text()) : null
      outdated = latest !== null && latest !== current
    } catch {
      // offline: ask again later
    }
  }

  const onVisible = () => {
    if (document.visibilityState !== 'visible') return
    void check().then(() => {
      const route = router.currentRoute.value
      if (outdated && SAFE_ROUTES.has(String(route.name))) reload(route.fullPath)
    })
  }
  document.addEventListener('visibilitychange', onVisible)

  router.beforeResolve((to, from) => {
    if (outdated && to.path !== from.path && reload(to.fullPath)) return false
    void check()
    return true
  })

  // Screens are separate files, and a new release removes the old ones: the
  // first visit to a screen would otherwise do nothing at all.
  let chunkMissing = false
  const onPreloadError = () => {
    chunkMissing = true
  }
  window.addEventListener('vite:preloadError', onPreloadError)
  router.onError((_err, to) => {
    if (chunkMissing) reload(to.fullPath)
    chunkMissing = false
  })

  return () => {
    document.removeEventListener('visibilitychange', onVisible)
    window.removeEventListener('vite:preloadError', onPreloadError)
  }
}
