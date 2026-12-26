import { describe, expect, it } from 'vitest'
import type { Member, MembershipInfo } from '../api/types'
import { buildTree, canActOn, canInvite, descendants, type TreeNode } from './tree'

const m = (id: number, by: number | null, extra: Partial<Member> = {}): Member => ({
  user_id: id,
  display_name: `U${id}`,
  avatar_url: null,
  role: 'member',
  status: 'active',
  invited_by: by,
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

  it('follows the invite policy', () => {
    expect(canInvite({ invite_policy: 'members', membership: member })).toBe(true)
    expect(canInvite({ invite_policy: 'moderators', membership: member })).toBe(false)
    expect(canInvite({ invite_policy: 'moderators', membership: mod })).toBe(true)
    expect(canInvite({ invite_policy: 'approval', membership: { ...member, status: 'pending' } })).toBe(false)
  })
})
