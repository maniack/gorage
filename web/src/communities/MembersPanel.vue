<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Community, Member, MemberStatus, Role } from '../api/types'
import UserAvatar from '../components/UserAvatar.vue'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { communitiesApi } from './api'
import MemberNode from './MemberNode.vue'
import { buildTree, descendants, isModerator, reachOfInvite } from './tree'
import LoadError from '../components/LoadError.vue'

const props = defineProps<{ community: Community }>()
const emit = defineEmits<{ changed: [] }>()
const { t } = useI18n()
const auth = useAuthStore()
const ui = useUiStore()
const api = communitiesApi(auth.api)

const members = ref<Member[] | null>(null)
const failed = ref(false)

async function load() {
  failed.value = false
  try {
    members.value = await api.members(props.community.id)
  } catch {
    failed.value = true
  }
}
onMounted(load)
watch(() => props.community.id, load)

const moderator = computed(() => isModerator(props.community.membership))
const pending = computed(() => members.value?.filter((m) => m.status === 'pending') ?? [])
const tree = computed(() => buildTree(members.value?.filter((m) => m.status !== 'pending') ?? []))

// Confirmation for suspensions; a cascade states how many people it affects.
// Suspensions and reinstatements are journaled: the dialog asks for the reason.
const confirm = ref<{ member: Member; status: 'suspended' | 'active'; cascade: boolean; count: number; reason: string } | null>(null)
const busy = ref(false)
const heir = ref<Member | null>(null)
const group = ref<{ uid: string; count: number; reason: string } | null>(null)

async function apply(member: Member, body: { role?: Role; status?: MemberStatus; reason?: string }, cascade = false) {
  busy.value = true
  try {
    const r = await api.setMember(props.community.id, member.user_id, body, cascade)
    ui.notify(cascade ? t('members.suspendedCascade', { name: member.display_name, n: r.cascaded.length }) : t('members.updated'))
    await load()
    emit('changed')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
    confirm.value = null
  }
}

function askSuspendInvite(uid: string) {
  group.value = { uid, count: reachOfInvite(members.value ?? [], uid, props.community.membership, auth.me?.id ?? 0), reason: '' }
}

async function suspendInvite(uid: string, reason: string) {
  busy.value = true
  try {
    const r = await api.suspendInvited(props.community.id, uid, reason.trim())
    ui.notify(t('members.suspendedInvite', { n: r.suspended.length }))
    await load()
    emit('changed')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
    group.value = null
  }
}

async function offerOwnership(member: Member) {
  busy.value = true
  try {
    await api.offerOwnership(props.community.id, member.user_id)
    ui.notify(t('ownership.offered'))
    emit('changed')
  } catch {
    ui.notify(t('errors.generic'), 'error')
  } finally {
    busy.value = false
    heir.value = null
  }
}

function onAction(member: Member, action: string) {
  switch (action) {
    case 'promote':
      return apply(member, { role: 'moderator' })
    case 'demote':
      return apply(member, { role: 'member' })
    case 'offer-ownership':
      heir.value = member
      return
    case 'reinstate':
      confirm.value = { member, status: 'active', cascade: false, count: 0, reason: '' }
      return
    case 'suspend':
    case 'suspend-tree':
      confirm.value = { member, status: 'suspended', cascade: action === 'suspend-tree', count: descendants(members.value ?? [], member.user_id), reason: '' }
  }
}
</script>

<template>
  <LoadError v-if="failed" @retry="load" />
  <v-progress-linear v-else-if="members === null" indeterminate color="primary" />

  <template v-else>
    <v-card v-if="moderator && pending.length" class="mb-4" :title="$t('members.pendingTitle')" data-testid="pending-members">
      <v-list>
        <v-list-item v-for="m in pending" :key="m.user_id" class="stack-append" :title="m.display_name" :subtitle="$t('members.waiting')">
          <template #prepend><UserAvatar :name="m.display_name" :url="m.avatar_url" /></template>
          <template #append>
            <v-btn color="primary" variant="flat" size="small" class="mr-2" :disabled="busy" data-testid="approve" @click="apply(m, { status: 'active' })">
              {{ $t('members.approve') }}
            </v-btn>
            <v-btn variant="text" size="small" :disabled="busy" @click="apply(m, { status: 'suspended' })">{{ $t('members.reject') }}</v-btn>
          </template>
        </v-list-item>
      </v-list>
    </v-card>

    <v-card :title="$t('members.treeTitle')" :subtitle="moderator ? $t('members.treeHint') : undefined">
      <v-card-text v-if="!moderator" class="pt-0 text-body-medium text-medium-emphasis" data-testid="members-near-hint">{{ $t('members.nearHint') }}</v-card-text>
      <v-list density="comfortable" data-testid="member-tree">
        <MemberNode v-for="n in tree" :key="n.member.user_id" :node="n" :depth="0" :community="community" :busy="busy" @action="onAction" @suspend-invite="askSuspendInvite" />
      </v-list>
    </v-card>
  </template>

  <v-dialog :model-value="heir !== null" max-width="480" @update:model-value="heir = null">
    <v-card v-if="heir" :title="$t('ownership.offerTitle', { name: heir.display_name })">
      <v-card-text>{{ $t('ownership.offerText') }}</v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="heir = null">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="primary" variant="flat" :loading="busy" data-testid="confirm-ownership" @click="offerOwnership(heir)">{{ $t('ownership.offer') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>

  <v-dialog :model-value="group !== null" max-width="480" @update:model-value="group = null">
    <v-card v-if="group">
      <v-card-title class="text-wrap">{{ $t('members.suspendInviteTitle', { uid: group.uid }) }}</v-card-title>
      <v-card-text>
        <p class="mb-3" data-testid="suspend-invite-text">{{ $t('members.suspendInviteText', { n: group.count }) }}</p>
        <v-textarea v-model="group.reason" :label="$t('journal.reasonLabel')" :hint="$t('journal.reasonHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="invite-reason" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="group = null">{{ $t('common.cancel') }}</v-btn>
        <v-btn color="error" variant="flat" :loading="busy" data-testid="confirm-suspend-invite" @click="suspendInvite(group.uid, group.reason)">{{ $t('members.suspend') }}</v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>

  <v-dialog :model-value="confirm !== null" max-width="480" @update:model-value="confirm = null">
    <v-card v-if="confirm" :title="$t(confirm.status === 'active' ? 'members.reinstateTitle' : 'members.suspendTitle', { name: confirm.member.display_name })">
      <v-card-text>
        <p v-if="confirm.status === 'suspended'" class="mb-3">{{ confirm.cascade ? $t('members.suspendTreeText', { n: confirm.count }) : $t('members.suspendText') }}</p>
        <v-textarea v-model="confirm.reason" :label="$t('journal.reasonLabel')" :hint="$t('journal.reasonHint')" persistent-hint rows="2" auto-grow maxlength="1000" variant="outlined" data-testid="member-reason" />
      </v-card-text>
      <v-card-actions>
        <v-spacer />
        <v-btn @click="confirm = null">{{ $t('common.cancel') }}</v-btn>
        <v-btn
          :color="confirm.status === 'active' ? 'primary' : 'error'"
          variant="flat"
          :loading="busy"
          data-testid="confirm-suspend"
          @click="apply(confirm.member, { status: confirm.status, reason: confirm.reason.trim() }, confirm.cascade)"
        >
          {{ $t(confirm.status === 'active' ? 'members.action.reinstate' : 'members.suspend') }}
        </v-btn>
      </v-card-actions>
    </v-card>
  </v-dialog>
</template>
