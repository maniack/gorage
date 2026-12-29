import type { Member, MembershipInfo } from '../api/types'

export interface TreeNode {
  member: Member
  children: TreeNode[] // brought in, but the invite is unknown
  invites: InviteGroup[]
}

export interface InviteGroup {
  uid: string
  children: TreeNode[]
}

// buildTree turns the flat member list into the invitation tree. Members
// whose inviter is not in the list (left, or hidden from this viewer) become
// roots, so nobody disappears.
export function buildTree(members: Member[]): TreeNode[] {
  const nodes = new Map<number, TreeNode>()
  const byJoin = [...members].sort((a, b) => a.joined_at.localeCompare(b.joined_at) || a.user_id - b.user_id)
  for (const m of byJoin) nodes.set(m.user_id, { member: m, children: [], invites: [] })
  const roots: TreeNode[] = []
  for (const m of byJoin) {
    const node = nodes.get(m.user_id)!
    const parent = m.invited_by !== null && m.invited_by !== m.user_id ? nodes.get(m.invited_by) : undefined
    if (!parent) roots.push(node)
    else if (m.invite_uid) groupOf(parent, m.invite_uid).children.push(node)
    else parent.children.push(node)
  }
  return roots
}

function groupOf(parent: TreeNode, uid: string): InviteGroup {
  let group = parent.invites.find((g) => g.uid === uid)
  if (!group) parent.invites.push((group = { uid, children: [] }))
  return group
}

// descendants counts everyone below a member, as the server's cascade walks it.
export function descendants(members: Member[], userId: number): number {
  const children = new Map<number, number[]>()
  for (const m of members) {
    if (m.invited_by !== null) children.set(m.invited_by, [...(children.get(m.invited_by) ?? []), m.user_id])
  }
  const seen = new Set<number>()
  const stack = [...(children.get(userId) ?? [])]
  while (stack.length) {
    const id = stack.pop()!
    if (id === userId || seen.has(id)) continue
    seen.add(id)
    stack.push(...(children.get(id) ?? []))
  }
  return seen.size
}

// reachOfInvite counts whom suspending an invite's group reaches, by the server's
// rules: people out of the moderator's reach are skipped, their invitees not.
export function reachOfInvite(members: Member[], uid: string, me: MembershipInfo | null, myUserId: number): number {
  const seen = new Set<Member>()
  const stack = members.filter((m) => m.invite_uid === uid)
  while (stack.length) {
    const m = stack.pop()!
    if (seen.has(m)) continue
    seen.add(m)
    stack.push(...members.filter((x) => x.invited_by === m.user_id))
  }
  return [...seen].filter((m) => m.status !== 'suspended' && canActOn(me, myUserId, m)).length
}

// Mirrors internal/app/access.go for showing actions; the server decides.
export function isModerator(m: MembershipInfo | null): boolean {
  return m?.status === 'active' && (m.role === 'moderator' || m.role === 'owner')
}

export function canActOn(me: MembershipInfo | null, myUserId: number, target: Member): boolean {
  if (!isModerator(me) || target.user_id === myUserId || target.role === 'owner') return false
  return target.role === 'moderator' ? me!.role === 'owner' : true
}

export function canInvite(c: { invite_policy: string; membership: MembershipInfo | null }): boolean {
  const m = c.membership
  return m?.status === 'active' && (c.invite_policy !== 'moderators' || isModerator(m))
}
