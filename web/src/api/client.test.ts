import { describe, expect, it, vi } from 'vitest'
import { ApiError, createApiClient } from './client'

function respond(status: number, body?: unknown, contentType = 'application/json; charset=utf-8') {
  return vi.fn<typeof fetch>().mockResolvedValue(
    new Response(body === undefined ? null : JSON.stringify(body), {
      status,
      headers: body === undefined ? {} : { 'Content-Type': contentType },
    }),
  )
}

describe('api client', () => {
  it('sends the bearer token and JSON body to /api/v1', async () => {
    const f = respond(200, { ok: true })
    const api = createApiClient(() => 'tok', { fetch: f })
    await expect(api.post('/things', { a: 1 })).resolves.toEqual({ ok: true })
    const [url, init] = f.mock.calls[0]!
    expect(url).toBe('/api/v1/things')
    expect(init?.method).toBe('POST')
    const h = new Headers(init?.headers)
    expect(h.get('Authorization')).toBe('Bearer tok')
    expect(h.get('Content-Type')).toBe('application/json')
    expect(init?.body).toBe('{"a":1}')
  })

  it('omits Authorization without a token', async () => {
    const f = respond(200, {})
    await createApiClient(() => null, { fetch: f }).get('/me')
    expect(new Headers(f.mock.calls[0]![1]?.headers).has('Authorization')).toBe(false)
  })

  it('returns undefined for 204', async () => {
    await expect(createApiClient(() => null, { fetch: respond(204) }).delete('/x')).resolves.toBeUndefined()
  })

  it('maps the error shape to ApiError', async () => {
    const f = respond(403, { error: { code: 'forbidden', message: 'not a member' } })
    const err = await createApiClient(() => null, { fetch: f }).get('/x').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 403, code: 'forbidden', message: 'not a member' })
  })

  it('falls back when the error body is not the API shape', async () => {
    const f = respond(502, '<html>bad gateway</html>', 'text/html')
    await expect(createApiClient(() => null, { fetch: f }).get('/x')).rejects.toMatchObject({ status: 502, code: 'http_502' })
  })

  it('reports network failures as status 0', async () => {
    const f = vi.fn<typeof fetch>().mockRejectedValue(new TypeError('Failed to fetch'))
    await expect(createApiClient(() => null, { fetch: f }).get('/x')).rejects.toMatchObject({ status: 0, code: 'network' })
  })

  it('reports a rejected token once, only when one was sent', async () => {
    const onUnauthorized = vi.fn()
    const f = respond(401, { error: { code: 'unauthorized', message: 'authentication required' } })
    await expect(createApiClient(() => 'tok', { fetch: f, onUnauthorized }).get('/me')).rejects.toMatchObject({ status: 401 })
    await expect(createApiClient(() => null, { fetch: f, onUnauthorized }).get('/me')).rejects.toMatchObject({ status: 401 })
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })

  it('passes FormData through without a JSON content type', async () => {
    const f = respond(200, {})
    const form = new FormData()
    form.append('photo', 'x')
    await createApiClient(() => null, { fetch: f }).post('/upload', form)
    const init = f.mock.calls[0]![1]
    expect(init?.body).toBe(form)
    expect(new Headers(init?.headers).has('Content-Type')).toBe(false)
  })

  it('retries a rate-limited read after Retry-After, then gives up', async () => {
    const limited = () => new Response(JSON.stringify({ error: { code: 'rate_limited', message: 'slow down' } }), {
      status: 429,
      headers: { 'Content-Type': 'application/json', 'Retry-After': '2' },
    })
    const sleep = vi.fn((_ms: number) => Promise.resolve())
    const f = vi.fn<typeof fetch>().mockResolvedValueOnce(limited()).mockResolvedValueOnce(new Response('{"ok":1}', { headers: { 'Content-Type': 'application/json' } }))
    await expect(createApiClient(() => null, { fetch: f, sleep }).get('/listings')).resolves.toEqual({ ok: 1 })
    expect(sleep).toHaveBeenCalledWith(2000, undefined)

    const always = vi.fn<typeof fetch>().mockImplementation(() => Promise.resolve(limited()))
    await expect(createApiClient(() => null, { fetch: always, sleep }).get('/listings')).rejects.toMatchObject({ status: 429, code: 'rate_limited' })
    expect(always).toHaveBeenCalledTimes(3)

    // Writes are never repeated behind the caller's back.
    const post = vi.fn<typeof fetch>().mockImplementation(() => Promise.resolve(limited()))
    await expect(createApiClient(() => null, { fetch: post, sleep }).post('/x', {})).rejects.toMatchObject({ status: 429 })
    expect(post).toHaveBeenCalledTimes(1)
  })
})
