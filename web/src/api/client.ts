// Thin fetch wrapper for /api/v1: bearer auth, JSON bodies and the uniform
// error shape {"error": {"code", "message"}} (DESIGN §6).

export const API_BASE = '/api/v1'

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly reason = '', // of a ban
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

export type TokenSource = () => string | null

export interface ApiClient {
  get<T>(path: string, init?: RequestInit): Promise<T>
  post<T>(path: string, body?: unknown, init?: RequestInit): Promise<T>
  patch<T>(path: string, body?: unknown, init?: RequestInit): Promise<T>
  put<T>(path: string, body?: unknown, init?: RequestInit): Promise<T>
  delete<T>(path: string, init?: RequestInit): Promise<T>
  file(path: string): Promise<Blob>
}

export interface ClientOptions {
  fetch?: typeof fetch
  // Called when the server rejects the token (401), before the error is thrown.
  onUnauthorized?: () => void
  // Waits before retrying a rate-limited read; injectable for tests.
  sleep?: (ms: number, signal?: AbortSignal | null) => Promise<void>
}

// A rate-limited read (429) is retried quietly: an ordinary user only meets
// the limit by scrolling very fast, and should not see an error for it.
const maxReadRetries = 2
const maxRetryWait = 10_000

function defaultSleep(ms: number, signal?: AbortSignal | null): Promise<void> {
  return new Promise((resolve, reject) => {
    const id = setTimeout(resolve, ms)
    signal?.addEventListener('abort', () => {
      clearTimeout(id)
      reject(new DOMException('aborted', 'AbortError'))
    })
  })
}

export function createApiClient(token: TokenSource, opts: ClientOptions = {}): ApiClient {
  const fetchImpl = opts.fetch ?? ((...a: Parameters<typeof fetch>) => fetch(...a))
  async function request<T>(method: string, path: string, body?: unknown, init: RequestInit = {}, file = false): Promise<T> {
    const headers = new Headers(init.headers)
    headers.set('Accept', 'application/json')
    const t = token()
    if (t) headers.set('Authorization', `Bearer ${t}`)
    let payload: BodyInit | undefined
    if (body instanceof FormData) {
      payload = body // the browser sets the multipart boundary
    } else if (body !== undefined) {
      headers.set('Content-Type', 'application/json')
      payload = JSON.stringify(body)
    }

    let res: Response
    for (let attempt = 0; ; attempt++) {
      try {
        res = await fetchImpl(API_BASE + path, { ...init, method, headers, body: payload })
      } catch (e) {
        if (e instanceof DOMException && e.name === 'AbortError') throw e
        throw new ApiError(0, 'network', 'network error')
      }
      if (res.status !== 429 || method !== 'GET' || attempt >= maxReadRetries) break
      const wait = Math.min(maxRetryWait, Math.max(1, Number(res.headers.get('Retry-After')) || 1) * 1000)
      await (opts.sleep ?? defaultSleep)(wait, init.signal)
    }

    if (file && res.ok) return (await res.blob()) as T
    if (res.status === 204) return undefined as T
    const isJSON = res.headers.get('Content-Type')?.includes('application/json') ?? false
    const data: unknown = isJSON ? await res.json().catch(() => undefined) : undefined
    if (!res.ok) {
      if (res.status === 401 && t) opts.onUnauthorized?.()
      const err = (data as { error?: { code?: unknown; message?: unknown; reason?: unknown } } | undefined)?.error
      throw new ApiError(
        res.status,
        typeof err?.code === 'string' ? err.code : 'http_' + res.status,
        typeof err?.message === 'string' ? err.message : res.statusText || 'request failed',
        typeof err?.reason === 'string' ? err.reason : '',
      )
    }
    return data as T
  }

  return {
    get: (path, init) => request('GET', path, undefined, init),
    post: (path, body, init) => request('POST', path, body, init),
    patch: (path, body, init) => request('PATCH', path, body, init),
    put: (path, body, init) => request('PUT', path, body, init),
    delete: (path, init) => request('DELETE', path, undefined, init),
    file: (path) => request<Blob>('GET', path, undefined, {}, true),
  }
}
