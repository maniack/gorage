// startAppPath maps a Mini App start parameter (t.me/<bot>/<app>?startapp=…)
// to an SPA path (DESIGN §8): inv_<code> opens an invite, l_<id> a listing,
// d_<id>_<code> a deal with the hand-over code the buyer showed.
// Anything else opens the feed.
export function startAppPath(param: string | undefined | null): string | null {
  if (!param) return null
  const invite = /^inv_([A-Za-z0-9_-]{1,64})$/.exec(param)
  if (invite) return '/join/' + invite[1]
  const listing = /^l_([1-9][0-9]{0,18})$/.exec(param)
  if (listing) return '/listings/' + listing[1]
  const deal = /^d_([1-9][0-9]{0,18})_([0-9]{6})$/.exec(param)
  if (deal) return `/deals/${deal[1]}?code=${deal[2]}`
  // A launch that proves a decision (FEDERATION §5); the page knows which.
  if (/^(lead|back)_[A-Za-z0-9_-]{43}$/.test(param)) return '/kept'
  return null
}

// miniAppLink opens an SPA path in the Mini App, where the sign-in needs no
// confirmation. The reverse of startAppPath; other paths open the feed.
export function miniAppLink(username: string, path: string): string {
  const invite = /^\/join\/([A-Za-z0-9_-]{1,64})$/.exec(path)
  const listing = /^\/listings\/([1-9][0-9]{0,18})$/.exec(path)
  const param = invite ? 'inv_' + invite[1] : listing ? 'l_' + listing[1] : ''
  return 'https://t.me/' + encodeURIComponent(username) + '?startapp' + (param && '=' + param)
}

// handoverLink is what the buyer's QR code holds. It only fills the code in:
// the seller still confirms. Without a bot it opens the website.
export function handoverLink(username: string | undefined, dealId: number, code: string, origin = window.location.origin): string {
  return username ? `https://t.me/${encodeURIComponent(username)}?startapp=d_${dealId}_${code}` : `${origin}/deals/${dealId}?code=${code}`
}

// proofLink reopens the Mini App so that Telegram signs param.
export function proofLink(username: string, param: string): string {
  return 'https://t.me/' + encodeURIComponent(username) + '?startapp=' + encodeURIComponent(param)
}

// botLink is the deep link that starts the bot (and so enables notifications).
export function botLink(username: string, payload = ''): string {
  return 'https://t.me/' + encodeURIComponent(username) + (payload ? '?start=' + encodeURIComponent(payload) : '')
}
