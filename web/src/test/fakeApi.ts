import { vi } from 'vitest'
import type { DevUser, Listing, Me, Trust } from '../api/types'

export const DEV_USERS: DevUser[] = [
  { tg_id: 100001, display_name: 'Anna Admin', username: 'anna', language: 'ru' },
  { tg_id: 100002, display_name: 'Boris', language: 'en' },
]

export interface Call {
  method: string
  path: string
  body: unknown
  auth: string | null
}

export type Route = (req: { body: unknown; auth: string | null }) => [number, unknown?]

export interface FakeApiOptions {
  dev?: boolean // dev sign-in available
  currency?: string | null // preferred currency of users signing in
  meStatus?: 401 | 403 // GET /me answers with this error
  admin?: boolean // the stored session's user (Boris) is an instance admin
  routes?: Record<string, Route> // extra "METHOD /api/v1/path" handlers
  rates?: Record<string, string> // GET /fx/rates: units per one unit of the base
  ratesAsOf?: string
  bot?: string // telegram_bot_username in the public config
  botStarted?: boolean // bot_started of every user
}

function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json; charset=utf-8' },
  })
}

const unauthorized = () => json(401, { error: { code: 'unauthorized', message: 'authentication required' } })

// fakeApi replaces global fetch with an in-memory /api/v1.
export function fakeApi(opts: FakeApiOptions = {}) {
  const calls: Call[] = []
  const makeMe = (u: DevUser): Me => ({
    id: u.tg_id - 100000,
    tg_id: u.tg_id,
    tg_username: u.username ?? null,
    display_name: u.display_name,
    name_custom: true,
    avatar_url: null,
    avatar_consent: false,
    has_telegram_photo: false,
    preferred_currency: opts.currency ?? null,
    language: u.language,
    bot_started: !!opts.botStarted,
    is_admin: u.tg_id === 100001 || (u.tg_id === 100002 && !!opts.admin),
    created_at: '2026-12-20T00:00:00Z',
  })
  // A previously stored token belongs to Boris.
  let me: Me = makeMe(DEV_USERS[1]!)

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const method = init?.method ?? 'GET'
    const body: unknown = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
    const auth = new Headers(init?.headers).get('Authorization')
    calls.push({ method, path: url.pathname, body, auth })
    const notFound = json(404, { error: { code: 'not_found', message: 'not found' } })

    const extra = opts.routes?.[`${method} ${url.pathname}${url.search}`] ?? opts.routes?.[`${method} ${url.pathname}`]
    if (extra) {
      const [status, resBody] = extra({ body, auth })
      return json(status, resBody)
    }

    switch (`${method} ${url.pathname}`) {
      case 'GET /api/v1/config':
        return json(200, { dev: opts.dev !== false, ...(opts.bot ? { telegram_bot_username: opts.bot } : {}) })
      case 'POST /api/v1/auth/telegram/widget':
      case 'POST /api/v1/auth/telegram/webapp': {
        if (!opts.bot) return notFound
        me = makeMe({ tg_id: 100003, display_name: 'Clara', language: 'en' })
        return json(200, { token: 'tok-tg', expires_at: '2027-01-19T00:00:00Z', user: me })
      }
      case 'GET /api/v1/dev/users':
        return opts.dev === false ? notFound : json(200, { users: DEV_USERS })
      case 'POST /api/v1/auth/dev': {
        const u = DEV_USERS.find((d) => d.tg_id === (body as { tg_id: number }).tg_id)
        if (!u || opts.dev === false) return notFound
        me = makeMe(u)
        return json(200, { token: `tok-${u.tg_id}`, expires_at: '2027-01-19T00:00:00Z', user: me })
      }
      case 'GET /api/v1/me':
        if (!auth || opts.meStatus === 401) return unauthorized()
        if (opts.meStatus === 403) return json(403, { error: { code: 'banned', message: 'account is banned', reason: 'asked for prepayment' } })
        return json(200, me)
      case 'PATCH /api/v1/me':
        if (!auth) return unauthorized()
        me = { ...me, ...(body as Partial<Me>) }
        return json(200, me)
      case 'DELETE /api/v1/auth/session':
        return json(204)
      case 'GET /api/v1/fx/rates':
        return json(200, { base: url.searchParams.get('base'), rates: opts.rates ?? {}, as_of: opts.rates ? (opts.ratesAsOf ?? new Date().toISOString()) : null })
      case 'GET /api/v1/communities':
        return json(200, { communities: [] })
      case 'GET /api/v1/listings':
        return json(200, { listings: [], next_cursor: null })
    }
    const listing = /^\/api\/v1\/listings\/(\d+)$/.exec(url.pathname)
    if (method === 'GET' && listing) return json(200, fakeListing(Number(listing[1])))
    return notFound
  })
  vi.stubGlobal('fetch', fetchMock)
  return { calls, fetch: fetchMock }
}

export function fakeListing(id: number, extra: Partial<Listing> = {}): Listing {
  return {
    id,
    title: `Listing ${id}`,
    description: 'A thing',
    category: 'furniture',
    condition: 'good',
    price_type: 'fixed',
    price_amount: '1500.00',
    currency: 'RUB',
    visibility: 'communities',
    status: 'active',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
    bumped_at: '2026-12-01T00:00:00Z',
    seller: { id: 1, display_name: 'Anna Admin', avatar_url: null, trust: fakeTrust() },
    favorite: false,
    is_mine: false,
    communities: [{ id: 7, title: 'Maple House' }],
    cover_url: null,
    photos: [],
    ...extra,
  }
}

export function fakeTrust(extra: Partial<Trust> = {}): Trust {
  return {
    deals: 3,
    auto_deals: 0,
    cancelled: 0,
    reservations: 3,
    tenure: null,
    listings: 2,
    positive: 2,
    negative: 0,
    rating: 100,
    since: '2026-01-01T00:00:00Z',
    newcomer: false,
    voucher: { deals: 15, rating: 95 },
    invitees: { count: 0, deals: 0, violations: 0 },
    ...extra,
  }
}
