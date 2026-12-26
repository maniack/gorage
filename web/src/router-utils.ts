// safeRedirect accepts only same-origin paths from ?redirect= so a crafted
// link cannot send a freshly signed-in user to another site.
export function safeRedirect(value: unknown): string {
  return typeof value === 'string' && value.startsWith('/') && !value.startsWith('//') && !value.startsWith('/\\') ? value : '/'
}
