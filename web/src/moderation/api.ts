import type { ApiClient } from '../api/client'
import type { Journal, Report } from '../api/types'

export type ModAction = 'hide_listing' | 'suspend_user' | 'dismiss'

export function moderationApi(api: ApiClient) {
  return {
    report: (body: { target_type: 'listing' | 'user'; target_id: number; reason: string; community_id?: number }) =>
      api.post<{ id: number; community_id: number }>('/reports', body),
    queue: (communityId: number, status: 'open' | 'closed') =>
      api.get<{ reports: Report[] }>(`/communities/${communityId}/reports?status=${status}`).then((r) => r.reports),
    resolve: (id: number, action: ModAction, cascade = false, reason = '') => api.patch<void>(`/reports/${id}`, { action, cascade, reason }),
    journal: (communityId: number) => api.get<Journal>(`/communities/${communityId}/journal`),
    ban: (userId: number, on: boolean) => (on ? api.put<void>(`/users/${userId}/ban`) : api.delete<void>(`/users/${userId}/ban`)),
  }
}
