import type { ApiClient } from '../api/client'
import type { Role } from '../api/types'

export interface ServerInfo {
  name: string
  url: string
}

export interface Backup {
  id: number
  community: string // title
  status: 'requested' | 'approved' | 'offered' | 'accepted' | 'connected' | 'disconnected' | 'leading' | 'moved'
  server: ServerInfo | null
  last_seen_at: string | null
  created_at: string
  connected_at: string | null
  copied_at: string | null // the last complete copy
  copy_problem: 'no_keys' | 'unreachable' | 'full' | 'failed' | null
  size: number // bytes kept here for another server
}

export interface BackupOffer {
  community: string
  members: number
  server: ServerInfo
  reply_code: string // empty until accepted
}

export interface Rescuer {
  user_id: number
  display_name: string
  role: Role
  key_added_at: string | null
}

export interface Kept {
  id: number
  community: string
  server: ServerInfo // where it is copied from
  copied_at: string | null
  role: Role
  rescuer: boolean
  can_lead: boolean
  lead_param: string
  community_id: number | null // set once this server leads
  moved_to: ServerInfo | null
  recovery: '' | 'requested' | 'done' | 'refused'
  recover_param: string
}

export interface Recovery {
  display_name: string
  tg_username: string | null
  status: 'requested' | 'done' | 'refused'
  created_at: string
}

export interface Uncopied {
  kind: 'listing' | 'message' | 'deal'
  id: number
  title: string
  count: number
}

export interface Moved {
  server: ServerInfo | null
  uncopied?: Uncopied[]
}

export interface Claim {
  server: ServerInfo
  by: string
  by_owner: boolean
  at: string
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
    deleteCopy: (id: number) => api.delete<void>(`/backups/${id}/copy`),
    rescuers: (communityId: number) => api.get<{ rescuers: Rescuer[]; server_code: string }>(`/communities/${communityId}/rescuers`),
    setRescuer: (communityId: number, userId: number, on: boolean) =>
      on ? api.put<void>(`/communities/${communityId}/rescuers/${userId}`) : api.delete<void>(`/communities/${communityId}/rescuers/${userId}`),
    setRescueKey: (communityId: number, key: string) => api.put<void>(`/communities/${communityId}/rescue-key`, { public_key: key }),
    kept: () => api.get<{ kept: Kept[] }>('/kept').then((r) => r.kept),
    lead: (id: number, initData: string) => api.post<{ community_id: number }>(`/kept/${id}/lead`, { init_data: initData }).then((r) => r.community_id),
    recover: (id: number, initData: string) => api.post<void>(`/kept/${id}/recover`, { init_data: initData }),
    recoveries: (id: number) => api.get<{ recoveries: Recovery[] }>(`/kept/${id}/recoveries`).then((r) => r.recoveries),
    rescueCode: (id: number) => api.post<{ code: string; expires_at: string }>(`/kept/${id}/rescue-code`),
    moved: (communityId: number) => api.get<Moved>(`/communities/${communityId}/moved`),
    claim: (communityId: number) => api.get<Claim>(`/communities/${communityId}/lead-claim`),
    decideClaim: (communityId: number, accept: boolean) => api.post<void>(`/communities/${communityId}/lead-claim`, { accept }),
    server: () => api.get<ServerBackups>('/server/backups'),
    accept: (code: string, accept: boolean) => api.post<BackupOffer>('/server/backups', { code, accept }),
  }
}
