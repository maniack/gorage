<script setup lang="ts">
import { mdiDotsVertical } from '@mdi/js'
import { computed } from 'vue'
import type { Community, Member } from '../api/types'
import UserAvatar from '../components/UserAvatar.vue'
import { useAuthStore } from '../stores/auth'
import { canActOn, type TreeNode } from './tree'

const props = defineProps<{ node: TreeNode; depth: number; community: Community; busy: boolean }>()
const emit = defineEmits<{ action: [Member, string] }>()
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
  <v-list-item :style="{ paddingInlineStart: `${16 + depth * 28}px` }" :class="{ 'text-disabled': m.status === 'suspended' }" data-testid="member">
    <template #prepend>
      <UserAvatar :name="m.display_name" :url="m.avatar_url" size="36" />
    </template>
    <v-list-item-title>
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
  <MemberNode v-for="c in node.children" :key="c.member.user_id" :node="c" :depth="depth + 1" :community="community" :busy="busy" @action="(x, a) => emit('action', x, a)" />
</template>
