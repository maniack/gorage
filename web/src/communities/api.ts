import type { ApiClient } from '../api/client'
import type { Community, Invite, InvitePolicy, InvitePreview, Member, MembershipInfo, MemberStatus, Role } from '../api/types'

export function communitiesApi(api: ApiClient) {
  return {
    list: () => api.get<{ communities: Community[] }>('/communities').then((r) => r.communities),
    get: (id: number) => api.get<Community>(`/communities/${id}`),
    create: (body: { slug: string; title: string; description: string; invite_policy: InvitePolicy }) =>
      api.post<Community>('/communities', body),
    update: (id: number, body: Partial<Pick<Community, 'title' | 'description' | 'invite_policy' | 'invite_quota'>>) =>
      api.patch<Community>(`/communities/${id}`, body),
    members: (id: number) => api.get<{ members: Member[] }>(`/communities/${id}/members`).then((r) => r.members),
    setMember: (id: number, userId: number, body: { role?: Role; status?: MemberStatus; reason?: string }, cascade = false) =>
      api.patch<{ member: MembershipInfo; cascaded: number[] }>(
        `/communities/${id}/members/${userId}${cascade ? '?cascade=true' : ''}`,
        body,
      ),
    offerOwnership: (id: number, userId: number) => api.post<void>(`/communities/${id}/ownership-offer`, { user_id: userId }),
    cancelOwnership: (id: number) => api.delete<void>(`/communities/${id}/ownership-offer`),
    acceptOwnership: (id: number) => api.post<void>(`/communities/${id}/ownership-offer/accept`),
    invites: (id: number) => api.get<{ invites: Invite[] }>(`/communities/${id}/invites`).then((r) => r.invites),
    createInvite: (id: number, body: { expires_in_hours: number; max_uses: number }) =>
      api.post<Invite>(`/communities/${id}/invites`, body),
    suspendInvited: (id: number, uid: string, reason: string) =>
      api.post<{ suspended: number[] }>(`/communities/${id}/invites/${encodeURIComponent(uid)}/suspend`, { reason }),
    revokeInvite: (code: string) => api.delete<void>(`/invites/${encodeURIComponent(code)}`),
    preview: (code: string) => api.get<InvitePreview>(`/invites/${encodeURIComponent(code)}`),
    accept: (code: string) =>
      api.post<{ community_id: number; membership: MembershipInfo }>(`/invites/${encodeURIComponent(code)}/accept`),
  }
}

// inviteLink is the web link; the Telegram startapp link arrives with the bot (PLAN step 12).
export function inviteLink(code: string, origin = window.location.origin): string {
  return `${origin}/join/${code}`
}
