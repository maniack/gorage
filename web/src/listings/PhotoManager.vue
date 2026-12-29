<script setup lang="ts">
import { mdiArrowLeft, mdiArrowRight, mdiCameraPlusOutline, mdiClose } from '@mdi/js'
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Photo } from '../api/types'
import { useAuthStore } from '../stores/auth'
import { useUiStore } from '../stores/ui'
import { listingsApi } from './api'
import { MAX_PHOTOS, move, PHOTO_TYPES, photoProblem } from './photoRules'

// Edits photos of an existing listing directly (listingId set); before the
// listing exists, it collects files in `pending` for the editor to upload
// right after creating it.
const props = defineProps<{ listingId?: number }>()
const photos = defineModel<Photo[]>('photos', { required: true })
const pending = defineModel<File[]>('pending', { required: true })
const { t } = useI18n()
const ui = useUiStore()
const api = listingsApi(useAuthStore().api)

const input = ref<HTMLInputElement | null>(null)
const uploading = ref(0)
const previews = ref(new Map<File, string>())
const count = computed(() => photos.value.length + pending.value.length + uploading.value)

function preview(f: File): string {
  let url = previews.value.get(f)
  if (!url) {
    url = URL.createObjectURL(f)
    previews.value.set(f, url)
  }
  return url
}
onBeforeUnmount(() => previews.value.forEach((u) => URL.revokeObjectURL(u)))

async function choose(e: Event) {
  const files = Array.from((e.target as HTMLInputElement).files ?? [])
  ;(e.target as HTMLInputElement).value = ''
  // The v-model does not update until the parent re-renders, so accepted
  // files are collected locally and committed once.
  const accepted: File[] = []
  for (const f of files) {
    if (count.value + accepted.length >= MAX_PHOTOS) {
      ui.notify(t('photos.limit', { n: MAX_PHOTOS }), 'error')
      break
    }
    const problem = photoProblem(f)
    if (problem) {
      ui.notify(t(`photos.problem.${problem}`, { name: f.name }), 'error')
      continue
    }
    accepted.push(f)
  }
  if (props.listingId === undefined) {
    pending.value = [...pending.value, ...accepted]
    return
  }
  uploading.value += accepted.length
  const uploaded: Photo[] = []
  for (const f of accepted) {
    try {
      uploaded.push(await api.uploadPhoto(props.listingId, f))
    } catch {
      ui.notify(t('photos.failed', { name: f.name }), 'error')
    } finally {
      uploading.value--
    }
  }
  photos.value = [...photos.value, ...uploaded]
}

async function remove(p: Photo) {
  try {
    await api.deletePhoto(props.listingId!, p.id)
    photos.value = photos.value.filter((x) => x.id !== p.id)
  } catch {
    ui.notify(t('errors.generic'), 'error')
  }
}

async function shift(i: number, delta: number) {
  const next = move(photos.value, i, delta)
  const before = photos.value
  photos.value = next
  try {
    photos.value = (await api.reorderPhotos(props.listingId!, next.map((p) => p.id))).photos
  } catch {
    photos.value = before
    ui.notify(t('errors.generic'), 'error')
  }
}

function unqueue(i: number) {
  const f = pending.value[i]!
  URL.revokeObjectURL(previews.value.get(f) ?? '')
  previews.value.delete(f)
  pending.value = pending.value.filter((_, j) => j !== i)
}
</script>

<template>
  <div class="photo-grid" data-testid="photo-manager">
    <div v-for="(p, i) in photos" :key="p.id" class="photo-tile" data-testid="photo-tile">
      <v-img :src="p.thumb_url" cover aspect-ratio="1" class="rounded-lg" />
      <v-chip v-if="i === 0" size="x-small" class="cover-chip" color="primary" variant="flat">{{ $t('photos.cover') }}</v-chip>
      <div class="tile-actions">
        <v-btn v-if="i > 0" :icon="mdiArrowLeft" size="x-small" variant="flat" :aria-label="$t('photos.left')" @click="shift(i, -1)" />
        <v-btn v-if="i < photos.length - 1" :icon="mdiArrowRight" size="x-small" variant="flat" :aria-label="$t('photos.right')" @click="shift(i, 1)" />
        <v-btn :icon="mdiClose" size="x-small" variant="flat" color="error" :aria-label="$t('photos.remove')" data-testid="photo-remove" @click="remove(p)" />
      </div>
    </div>
    <div v-for="(f, i) in pending" :key="f.name + i" class="photo-tile" data-testid="photo-pending">
      <v-img :src="preview(f)" cover aspect-ratio="1" class="rounded-lg" />
      <div class="tile-actions">
        <v-btn :icon="mdiClose" size="x-small" variant="flat" color="error" :aria-label="$t('photos.remove')" @click="unqueue(i)" />
      </div>
    </div>
    <div v-for="n in uploading" :key="'u' + n" class="photo-tile d-flex align-center justify-center">
      <v-progress-circular indeterminate color="primary" />
    </div>
    <button v-if="count < MAX_PHOTOS" type="button" class="photo-tile add-tile" data-testid="photo-add" @click="input?.click()">
      <v-icon :icon="mdiCameraPlusOutline" size="32" />
      <span class="text-body-small">{{ $t('photos.add') }}</span>
    </button>
    <input ref="input" type="file" :accept="PHOTO_TYPES.join(',')" multiple hidden data-testid="photo-input" @change="choose" />
  </div>
  <div class="text-body-small text-medium-emphasis mt-2">{{ $t('photos.hint', { n: MAX_PHOTOS }) }}</div>
</template>

<style scoped>
.photo-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(104px, 1fr));
  gap: 8px;
}
.photo-tile {
  position: relative;
  aspect-ratio: 1;
  border-radius: 8px;
  background: rgba(var(--v-theme-primary), 0.08);
}
.add-tile {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 4px;
  border: 2px dashed rgba(var(--v-theme-primary), 0.4);
  color: rgb(var(--v-theme-primary));
  cursor: pointer;
}
.cover-chip {
  position: absolute;
  left: 4px;
  bottom: 4px;
}
.tile-actions {
  position: absolute;
  top: 4px;
  right: 4px;
  display: flex;
  gap: 2px;
}
</style>
