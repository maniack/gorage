<script setup lang="ts">
import { mdiDotsVertical, mdiLinkVariant } from '@mdi/js'
import { computed } from 'vue'
import type { Community, Member } from '../api/types'
import UserAvatar from '../components/UserAvatar.vue'
import { useAuthStore } from '../stores/auth'
import { canActOn, isModerator, type TreeNode } from './tree'

const props = defineProps<{ node: TreeNode; depth: number; community: Community; busy: boolean }>()
const emit = defineEmits<{ action: [Member, string]; suspendInvite: [string] }>()
const auth = useAuthStore()

const m = computed(() => props.node.member)
const actions = computed(() => {
  const me = props.community.membership
  if (!canActOn(me, auth.me?.id ?? 0, m.value)) return []
  const out: string[] = []
  if (me?.role === 'owner' && m.value.status === 'active') out.push(m.value.role === 'moderator' ? 'demote' : 'promote')
  if (m.value.status === 'suspended') out.push('reinstate')
  else out.push('suspend', 'suspend-tree')
  // One offer at a time; it is withdrawn at the top of the page.
  if (me?.role === 'owner' && m.value.status === 'active' && !props.community.ownership_offer && !props.community.moved) out.push('offer-ownership')
  return out
})
</script>

<template>
  <v-list-item :style="{ paddingInlineStart: `${16 + depth * 16}px` }" :class="{ 'text-disabled': m.status === 'suspended' }" data-testid="member">
    <template #prepend>
      <UserAvatar :name="m.display_name" :url="m.avatar_url" size="36" />
    </template>
    <v-list-item-title class="text-wrap">
      {{ m.display_name }}
      <span v-if="m.user_id === auth.me?.id" class="text-medium-emphasis">({{ $t('members.you') }})</span>
    </v-list-item-title>
    <template #append>
      <v-chip v-if="m.role !== 'member'" size="small" color="primary" variant="tonal" class="mr-1">{{ $t(`role.${m.role}`) }}</v-chip>
      <v-chip v-if="m.status === 'suspended'" size="small" color="error" variant="tonal" class="mr-1">{{ $t('status.suspended') }}</v-chip>
      <v-menu v-if="actions.length" location="bottom end">
        <template #activator="{ props: menu }">
          <v-btn v-bind="menu" :icon="mdiDotsVertical" variant="text" size="small" :disabled="busy" :aria-label="$t('members.actions')" data-testid="member-actions" />
        </template>
        <v-list density="compact">
          <v-list-item v-for="a in actions" :key="a" :title="$t(`members.action.${a}`)" :data-testid="'action-' + a" @click="emit('action', m, a)" />
        </v-list>
      </v-menu>
    </template>
  </v-list-item>
  <!-- Unknown invites first: below a group they would seem to belong to it. -->
  <MemberNode v-for="c in node.children" :key="c.member.user_id" :node="c" :depth="depth + 2" :community="community" :busy="busy" @action="(x, a) => emit('action', x, a)" @suspend-invite="(uid) => emit('suspendInvite', uid)" />
  <template v-for="g in node.invites" :key="g.uid">
    <v-list-item density="compact" :style="{ paddingInlineStart: `${16 + (depth + 1) * 16}px` }" class="text-medium-emphasis" data-testid="invite-group">
      <v-list-item-title class="text-body-medium text-wrap">
        <v-icon :icon="mdiLinkVariant" size="16" class="mr-1" />{{ $t('members.invite') }} <span class="text-mono">#{{ g.uid }}</span>
      </v-list-item-title>
      <template v-if="isModerator(community.membership)" #append>
        <v-menu location="bottom end">
          <template #activator="{ props: menu }">
            <v-btn v-bind="menu" :icon="mdiDotsVertical" variant="text" size="small" :disabled="busy" :aria-label="$t('members.inviteActions', { uid: g.uid })" data-testid="invite-actions" />
          </template>
          <v-list density="compact">
            <v-list-item :title="$t('members.action.suspend-invite')" data-testid="action-suspend-invite" @click="emit('suspendInvite', g.uid)" />
          </v-list>
        </v-menu>
      </template>
    </v-list-item>
    <MemberNode v-for="c in g.children" :key="c.member.user_id" :node="c" :depth="depth + 2" :community="community" :busy="busy" @action="(x, a) => emit('action', x, a)" @suspend-invite="(uid) => emit('suspendInvite', uid)" />
  </template>
</template>

<style scoped>
.text-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
</style>
