import type { ApiClient } from '../api/client'
import type { Deal, Profile } from '../api/types'

export function dealsApi(api: ApiClient) {
  return {
    reserve: (listingId: number, buyerId: number, agreedPrice?: string) =>
      api.post<Deal>(`/listings/${listingId}/deals`, { buyer_id: buyerId, ...(agreedPrice ? { agreed_price: agreedPrice } : {}) }),
    get: (id: number) => api.get<Deal>(`/deals/${id}`),
    confirm: (id: number) => api.post<Deal>(`/deals/${id}/confirm`),
    handOver: (id: number, code: string) => api.post<Deal>(`/deals/${id}/handover`, { code }),
    cancel: (id: number) => api.post<Deal>(`/deals/${id}/cancel`),
    review: (id: number, positive: boolean, text: string) => api.post<void>(`/deals/${id}/review`, { positive, text }),
    waitlist: (listingId: number, on: boolean) => (on ? api.put<void>(`/listings/${listingId}/waitlist`) : api.delete<void>(`/listings/${listingId}/waitlist`)),
    profile: (userId: number) => api.get<Profile>(`/users/${userId}`),
  }
}
