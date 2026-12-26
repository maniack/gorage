<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '../api/client'
import type { Community, InvitePolicy } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { communitiesApi } from './api'
import PolicySelect from './PolicySelect.vue'

const open = defineModel<boolean>({ required: true })
const emit = defineEmits<{ created: [Community] }>()
const { t } = useI18n()
const api = communitiesApi(useAuthStore().api)

const title = ref('')
const slug = ref('')
const slugEdited = ref(false)
const description = ref('')
const policy = ref<InvitePolicy>('members')
const busy = ref(false)
const error = ref('')

watch(open, (v) => {
  if (v) {
    title.value = slug.value = description.value = error.value = ''
    slugEdited.value = false
    policy.value = 'members'
  }
})

// Suggest a slug from Latin titles; Cyrillic titles need one typed by hand.
watch(title, (v) => {
  if (!slugEdited.value) {
    slug.value = v
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 40)
  }
})

const slugRule = (v: string) => /^[a-z0-9]+(-[a-z0-9]+)*$/.test(v) && v.length >= 3 && v.length <= 40 ? true : t('communities.slugHint')
const valid = computed(() => title.value.trim() !== '' && slugRule(slug.value) === true)

async function submit() {
  busy.value = true
  error.value = ''
  try {
    const c = await api.create({ title: title.value.trim(), slug: slug.value, description: description.value.trim(), invite_policy: policy.value })
    open.value = false
    emit('created', c)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'conflict' ? t('communities.slugTaken') : t('errors.generic')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <v-dialog v-model="open" max-width="560">
    <v-card :title="$t('communities.new')">
      <v-form @submit.prevent="submit">
        <v-card-text class="d-flex flex-column ga-3">
          <v-text-field v-model="title" :label="$t('communities.title')" maxlength="100" autofocus data-testid="community-title" />
          <v-text-field
            v-model="slug"
            :label="$t('communities.slug')"
            :rules="[slugRule]"
            :hint="$t('communities.slugHint')"
            prefix="/"
            data-testid="community-slug"
            @update:model-value="slugEdited = true"
          />
          <v-textarea v-model="description" :label="$t('communities.description')" rows="2" auto-grow maxlength="2000" variant="outlined" />
          <PolicySelect v-model="policy" />
          <v-alert v-if="error" type="error" variant="tonal">{{ error }}</v-alert>
        </v-card-text>
        <v-card-actions>
          <v-spacer />
          <v-btn @click="open = false">{{ $t('common.cancel') }}</v-btn>
          <v-btn type="submit" color="primary" variant="flat" :disabled="!valid" :loading="busy" data-testid="community-create">
            {{ $t('common.create') }}
          </v-btn>
        </v-card-actions>
      </v-form>
    </v-card>
  </v-dialog>
</template>
