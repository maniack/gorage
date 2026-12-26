import { describe, expect, it } from 'vitest'
import { detectLocale } from './i18n'

function fakeWindow(opts: { saved?: string; tg?: string; languages?: string[] }): Window {
  const store = new Map<string, string>()
  if (opts.saved) store.set('gorage.locale', opts.saved)
  return {
    localStorage: { getItem: (k: string) => store.get(k) ?? null } as Storage,
    navigator: { languages: opts.languages ?? [], language: opts.languages?.[0] ?? '' } as unknown as Navigator,
    Telegram: opts.tg ? { WebApp: { initDataUnsafe: { user: { language_code: opts.tg } } } } : undefined,
  } as unknown as Window
}

describe('detectLocale', () => {
  it.each([
    ['saved choice wins', { saved: 'en', tg: 'ru', languages: ['ru'] }, 'en'],
    ['telegram beats browser', { tg: 'ru', languages: ['en-US'] }, 'ru'],
    ['browser region tag', { languages: ['ru-RU', 'en'] }, 'ru'],
    ['first supported browser language', { languages: ['de-DE', 'ru'] }, 'ru'],
    ['unsupported everything', { tg: 'de', languages: ['fr'] }, 'en'],
    ['garbage saved value is ignored', { saved: 'xx', languages: ['ru'] }, 'ru'],
  ])('%s', (_, opts, want) => {
    expect(detectLocale(fakeWindow(opts))).toBe(want)
  })
})

describe('plurals', () => {
  it('uses three Russian forms and zero', async () => {
    const { createAppI18n } = await import('./i18n')
    const { t } = createAppI18n('ru').global
    expect([0, 1, 2, 5, 11, 21, 22, 25, 111].map((n) => t('communities.members', n))).toEqual([
      'нет участников',
      '1 участник',
      '2 участника',
      '5 участников',
      '11 участников',
      '21 участник',
      '22 участника',
      '25 участников',
      '111 участников',
    ])
    const en = createAppI18n('en').global
    expect([0, 1, 3].map((n) => en.t('communities.members', n))).toEqual(['no members', '1 member', '3 members'])
  })

  it('has four Russian forms (zero first) wherever a message is plural', async () => {
    const ru = (await import('./locales/ru.json')).default as Record<string, unknown>
    const walk = (o: Record<string, unknown>, pre = ''): [string, string][] =>
      Object.entries(o).flatMap(([k, v]) => (typeof v === 'object' && v ? walk(v as Record<string, unknown>, pre + k + '.') : [[pre + k, String(v)]]))
    const broken = walk(ru).filter(([, v]) => v.includes(' | ') && v.split(' | ').length !== 4)
    expect(broken).toEqual([])
    const { createAppI18n } = await import('./i18n')
    const { t } = createAppI18n('ru').global
    expect([0, 1, 2, 5, 21].map((n) => t('trust.deals', n))).toEqual(['0 сделок', '1 сделка', '2 сделки', '5 сделок', '21 сделка'])
  })
})
