// Notifications are rendered for Telegram's HTML subset; in the app they are
// shown as plain text (never inserted as HTML).
export function htmlToText(html: string): string {
  return new DOMParser().parseFromString(html, 'text/html').documentElement.textContent ?? ''
}
