import type { Member, MembershipInfo } from '../api/types'

export interface TreeNode {
  member: Member
  children: TreeNode[]
}

// buildTree turns the flat member list into the invitation tree. Members
// whose inviter is not in the list (left, or hidden from this viewer) become
// roots, so nobody disappears.
export function buildTree(members: Member[]): TreeNode[] {
  const nodes = new Map<number, TreeNode>()
  const byJoin = [...members].sort((a, b) => a.joined_at.localeCompare(b.joined_at) || a.user_id - b.user_id)
  for (const m of byJoin) nodes.set(m.user_id, { member: m, children: [] })
  const roots: TreeNode[] = []
  for (const m of byJoin) {
    const node = nodes.get(m.user_id)!
    const parent = m.invited_by !== null && m.invited_by !== m.user_id ? nodes.get(m.invited_by) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  return roots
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
