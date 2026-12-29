import type { ApiClient } from '../api/client'
import type { DeletionRequest, Journal, Report, WaitingDeletion } from '../api/types'

export type ModAction = 'hide_listing' | 'suspend_user' | 'dismiss'

export function moderationApi(api: ApiClient) {
  return {
    report: (body: { target_type: 'listing' | 'user'; target_id: number; reason: string; community_id?: number }) =>
      api.post<{ id: number; community_id: number }>('/reports', body),
    queue: (communityId: number, status: 'open' | 'closed') =>
      api.get<{ reports: Report[] }>(`/communities/${communityId}/reports?status=${status}`).then((r) => r.reports),
    resolve: (id: number, action: ModAction, cascade = false, reason = '') => api.patch<void>(`/reports/${id}`, { action, cascade, reason }),
    journal: (communityId: number) => api.get<Journal>(`/communities/${communityId}/journal`),
    ban: (userId: number, reason: string) => api.put<void>(`/users/${userId}/ban`, { reason }),
    deletionRequest: () => api.get<{ request: DeletionRequest | null }>('/me/deletion-request').then((r) => r.request),
    askDeletion: (message: string) => api.put<void>('/me/deletion-request', { message }),
    withdrawDeletion: () => api.delete<void>('/me/deletion-request'),
    deletionRequests: () => api.get<{ requests: WaitingDeletion[] }>('/deletion-requests').then((r) => r.requests),
    answerDeletion: (userId: number, approve: boolean, reason = '') => api.patch<void>(`/deletion-requests/${userId}`, { approve, reason }),
    unban: (userId: number) => api.delete<void>(`/users/${userId}/ban`),
  }
}
