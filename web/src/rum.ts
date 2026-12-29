// Sign-in steps for real user monitoring. If the operator adds Grafana Faro to
// the page, it exposes window.faro; without it nothing is sent anywhere.
// Attributes are fixed words and error codes, never names, ids or paths.

interface Faro {
  api?: { pushEvent?: (name: string, attributes?: Record<string, string>) => void }
}

const WAIT_MS = 30_000 // Faro loads after the page; give up after this
let queue: [string, Record<string, string>][] = []
let timer: ReturnType<typeof setInterval> | undefined
let deadline = 0

function flush(): boolean {
  const api = (window as { faro?: Faro }).faro?.api
  if (typeof api?.pushEvent !== 'function') return false
  const events = queue
  queue = []
  try {
    for (const [name, attributes] of events) api.pushEvent(name, attributes)
  } catch {
    // monitoring must never break the sign-in
  }
  return true
}

export function track(name: string, attributes: Record<string, string> = {}) {
  queue.push([name, attributes])
  if (flush() || timer) return
  deadline = Date.now() + WAIT_MS
  timer = setInterval(() => {
    if (!flush() && Date.now() < deadline) return
    queue = []
    clearInterval(timer)
    timer = undefined
  }, 500)
}
