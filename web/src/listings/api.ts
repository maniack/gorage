import type { ApiClient } from '../api/client'
import type { Listing, ListingInput, ListingPage, Photo } from '../api/types'

export type FeedQuery = Record<string, string | undefined>

export function listingsApi(api: ApiClient) {
  return {
    feed: (query: FeedQuery, cursor?: string | null) => {
      const q = new URLSearchParams()
      for (const [k, v] of Object.entries(query)) if (v) q.set(k, v)
      if (cursor) q.set('cursor', cursor)
      const s = q.toString()
      return api.get<ListingPage>('/listings' + (s ? '?' + s : ''))
    },
    get: (id: number) => api.get<Listing>(`/listings/${id}`),
    create: (body: ListingInput) => api.post<Listing>('/listings', body),
    update: (id: number, body: Partial<ListingInput>) => api.patch<Listing>(`/listings/${id}`, body),
    remove: (id: number) => api.delete<void>(`/listings/${id}`),
    uploadPhoto: (id: number, file: Blob) => {
      const form = new FormData()
      form.append('photo', file)
      return api.post<Photo>(`/listings/${id}/photos`, form)
    },
    deletePhoto: (id: number, photoId: number) => api.delete<void>(`/listings/${id}/photos/${photoId}`),
    reorderPhotos: (id: number, photoIds: number[]) => api.patch<{ photos: Photo[] }>(`/listings/${id}/photos`, { photo_ids: photoIds }),
    favorite: (id: number, on: boolean) => (on ? api.put<void>(`/listings/${id}/favorite`) : api.delete<void>(`/listings/${id}/favorite`)),
  }
}
