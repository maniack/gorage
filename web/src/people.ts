import type { Composer } from 'vue-i18n'
import type { Person } from './api/types'

// A short line about a hidden seller for cards: the track record instead of
// the name.
export function trustLine(t: Composer['t'], p: Person): string {
  if (p.display_name) return p.display_name
  const tr = p.trust
  if (!tr) return t('person.seller')
  if (tr.newcomer) return t('trust.newcomer')
  if (tr.deals === 0) return t('trust.noDeals')
  return t('trust.deals', tr.deals)
}
