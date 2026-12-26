// startAppPath maps a Mini App start parameter (t.me/<bot>/<app>?startapp=…)
// to an SPA path (DESIGN §8): inv_<code> opens an invite, l_<id> a listing.
// Anything else opens the feed.
export function startAppPath(param: string | undefined | null): string | null {
  if (!param) return null
  const invite = /^inv_([A-Za-z0-9_-]{1,64})$/.exec(param)
  if (invite) return '/join/' + invite[1]
  const listing = /^l_([1-9][0-9]{0,18})$/.exec(param)
  if (listing) return '/listings/' + listing[1]
  return null
}

// botLink is the deep link that starts the bot (and so enables notifications).
export function botLink(username: string, payload = ''): string {
  return 'https://t.me/' + encodeURIComponent(username) + (payload ? '?start=' + encodeURIComponent(payload) : '')
}
