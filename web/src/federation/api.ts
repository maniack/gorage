import type { ApiClient } from '../api/client'

export interface ServerInfo {
  name: string
  url: string
}

export interface Backup {
  id: number
  community: string // title
  status: 'requested' | 'approved' | 'offered' | 'accepted' | 'connected' | 'disconnected'
  server: ServerInfo | null
  last_seen_at: string | null
  created_at: string
  connected_at: string | null
}

export interface BackupOffer {
  community: string
  members: number
  server: ServerInfo
  reply_code: string // empty until accepted
}

export interface ServerBackups {
  reply_code: string
  kept: Backup[]
  requested: Backup[]
}

export function backupsApi(api: ApiClient) {
  return {
    list: (communityId: number) => api.get<{ backups: Backup[] }>(`/communities/${communityId}/backups`).then((r) => r.backups),
    request: (communityId: number) => api.post<Backup>(`/communities/${communityId}/backups`),
    approve: (id: number) => api.post<Backup>(`/backups/${id}/approve`),
    code: (id: number) => api.post<{ code: string; expires_at: string }>(`/backups/${id}/code`),
    confirm: (id: number, replyCode: string) => api.post<Backup>(`/backups/${id}/confirm`, { reply_code: replyCode }),
    disconnect: (id: number) => api.delete<void>(`/backups/${id}`),
    server: () => api.get<ServerBackups>('/server/backups'),
    accept: (code: string, accept: boolean) => api.post<BackupOffer>('/server/backups', { code, accept }),
  }
}
