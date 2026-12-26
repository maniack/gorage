// Client-side checks mirror the server (internal/media) to fail fast; the
// server still decides.
export const MAX_PHOTOS = 10
export const MAX_PHOTO_BYTES = 10 * 1024 * 1024
export const PHOTO_TYPES = ['image/jpeg', 'image/png', 'image/webp']

export type PhotoProblem = 'type' | 'size' | null

export function photoProblem(file: { type: string; size: number }): PhotoProblem {
  if (!PHOTO_TYPES.includes(file.type)) return 'type'
  if (file.size > MAX_PHOTO_BYTES) return 'size'
  return null
}

// move returns a copy of list with the item at index moved by delta.
export function move<T>(list: readonly T[], index: number, delta: number): T[] {
  const to = index + delta
  if (to < 0 || to >= list.length) return [...list]
  const out = [...list]
  const [item] = out.splice(index, 1)
  out.splice(to, 0, item!)
  return out
}
