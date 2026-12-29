import { describe, expect, it } from 'vitest'
import type { Member, MembershipInfo } from '../api/types'
import { buildTree, canActOn, canInvite, descendants, reachOfInvite, type TreeNode } from './tree'

const m = (id: number, by: number | null, extra: Partial<Member> = {}): Member => ({
  user_id: id,
  display_name: `U${id}`,
  avatar_url: null,
  role: 'member',
  status: 'active',
  invited_by: by,
  invite_uid: null,
  joined_at: `2026-01-0${id}T00:00:00Z`,
  ...extra,
})

const shape = (nodes: TreeNode[]): unknown => nodes.map((n) => [n.member.user_id, shape(n.children)])

describe('invitation tree', () => {
  const members = [m(3, 2), m(1, null, { role: 'owner' }), m(2, 1), m(4, 3), m(5, 2), m(6, 99)]

  it('nests members under their inviter and keeps orphans as roots', () => {
    expect(shape(buildTree(members))).toEqual([
      [1, [[2, [[3, [[4, []]]], [5, []]]]]],
      [6, []],
    ])
  })

  it('groups invitees by invite, in the order of joining; an unknown invite makes no group', () => {
    const by = (uid: string) => ({ invite_uid: uid })
    const [root] = buildTree([m(1, null), m(5, 1, by('B')), m(2, 1, by('A')), m(3, 1), m(4, 1, by('A')), m(6, 2, by('C'))])
    const groups = (n: TreeNode) => n.invites.map((g) => [g.uid, g.children.map((c) => c.member.user_id)])
    expect(root!.children.map((c) => c.member.user_id)).toEqual([3])
    expect(groups(root!)).toEqual([
      ['A', [2, 4]],
      ['B', [5]],
    ])
    expect(groups(root!.invites[0]!.children[0]!)).toEqual([['C', [6]]])
  })

  it('makes no group for a member whose inviter is not in the list', () => {
    expect(buildTree([m(2, 9, { invite_uid: 'A' })]).map((n) => n.member.user_id)).toEqual([2])
  })

  it('counts descendants like the server cascade', () => {
    expect(descendants(members, 2)).toBe(3)
    expect(descendants(members, 4)).toBe(0)
    expect(descendants([m(1, 2), m(2, 1)], 1)).toBe(1) // terminates on a cycle
  })
})

describe('permissions', () => {
  const owner: MembershipInfo = { role: 'owner', status: 'active', joined_at: '' }
  const mod: MembershipInfo = { role: 'moderator', status: 'active', joined_at: '' }
  const member: MembershipInfo = { role: 'member', status: 'active', joined_at: '' }

  it('lets moderators act on members, owners on moderators, nobody on owners or themselves', () => {
    expect(canActOn(mod, 10, m(1, null))).toBe(true)
    expect(canActOn(mod, 10, m(1, null, { role: 'moderator' }))).toBe(false)
    expect(canActOn(owner, 10, m(1, null, { role: 'moderator' }))).toBe(true)
    expect(canActOn(owner, 10, m(1, null, { role: 'owner' }))).toBe(false)
    expect(canActOn(owner, 1, m(1, null))).toBe(false)
    expect(canActOn(member, 10, m(1, null))).toBe(false)
  })

  it('counts whom suspending an invite reaches', () => {
    const by = (uid: string, extra: Partial<Member> = {}) => ({ invite_uid: uid, ...extra })
    const all = [
      m(1, null, { role: 'owner' }),
      m(2, 1, by('A')),
      m(3, 1, by('A', { role: 'moderator' })),
      m(4, 3, by('B')),
      m(5, 1, by('A', { status: 'suspended' })),
      m(6, 1, by('C')),
      m(7, 1, by('A', { status: 'pending' })),
    ]
    expect(reachOfInvite(all, 'A', owner, 1)).toBe(4) // 2, 3, 4, 7
    expect(reachOfInvite(all, 'A', mod, 6)).toBe(3) // not the other moderator
    expect(reachOfInvite(all, 'A', member, 6)).toBe(0)
    expect(reachOfInvite(all, 'nope', owner, 1)).toBe(0)
  })

  it('follows the invite policy', () => {
    expect(canInvite({ invite_policy: 'members', membership: member })).toBe(true)
    expect(canInvite({ invite_policy: 'moderators', membership: member })).toBe(false)
    expect(canInvite({ invite_policy: 'moderators', membership: mod })).toBe(true)
    expect(canInvite({ invite_policy: 'approval', membership: { ...member, status: 'pending' } })).toBe(false)
  })
})
