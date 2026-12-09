<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import HeroAssetStatus from './HeroAssetStatus.vue'
import InspectorHero from './InspectorHero.vue'
import TechSpecGrid from './TechSpecGrid.vue'
import type { MovieDraft } from './MovieOverviewTab.vue'
import * as api from '@/api/library'
import type { MediaItem, MediaInspection } from '@/api/types'
import MovieFieldLock from './MovieFieldLock.vue'

const props = withDefaults(defineProps<{
  draft: MovieDraft
  item: MediaItem
  backdropUrl?: string
  logoUrl?: string
  primaryAction: boolean
  isEditing: boolean
  isWritable?: boolean
  isSaving?: boolean
  mutationsBlocked?: boolean
  locksDisabled?: boolean
  labels: Record<string, string>
  inspection?: MediaInspection | null
  inspectionLoading?: boolean
}>(), {
  isWritable: true,
  isSaving: false,
  mutationsBlocked: false,
  inspection: null,
  inspectionLoading: false,
})

const emit = defineEmits<{
  toggleLock: [field: string]
  toggleEdit: []
  cancelEdit: []
  saveEdit: []
  scrape: []
  close: []
}>()

const resolvedPoster = computed(() => {
  if (props.item.posterUrl) return props.item.posterUrl
  if (props.draft.posterUrl) return props.draft.posterUrl
  const localPoster = props.item.sidecars.find(s => {
    const filename = s.relativePath.split('/').pop()?.toLowerCase() || ''
    return ['poster', 'folder', 'cover'].some(k => filename === k || filename.startsWith(k + '.'))
  })
  if (localPoster) {
    return api.mediaArtworkUrl(props.item.id, localPoster.relativePath)
  }
  return ''
})

function formatRuntime(minutes: number | null): string {
  if (!minutes || minutes <= 0) return '—'
  const h = Math.floor(minutes / 60)
  const m = minutes % 60
  if (h > 0) return `${h}h ${m}m`
  return `${m}m`
}

const techSpecs = computed(() => {
  const specs: string[] = []
  const video = props.inspection?.video[0]
  const audio = props.inspection?.audio[0]
  if (video?.width && video.height) specs.push(`${video.width}×${video.height}`)
  if (video?.codec) specs.push(`${video.codec.toUpperCase()}${video.bitDepth ? ` ${video.bitDepth}-bit` : ''}`)
  if (video?.hdr) specs.push(video.hdr)
  if (audio?.codec) specs.push(`${audio.codec.toUpperCase()} ${audio.channelLayout || `${audio.channels} ch`}`)
  if (props.inspection?.subtitles.length) specs.push(`${props.inspection.subtitles.length} ${props.labels.subtitleTracks || 'subtitle tracks'}`)
  return specs
})

const logoFailed = ref(false)
watch(() => props.logoUrl, () => { logoFailed.value = false })
const showClearLogo = computed(() => Boolean(!props.isEditing && props.logoUrl && !logoFailed.value))

const assetHealth = computed(() => {
  const sidecars = props.item.sidecars || []
  const hasNfo = sidecars.some(s => s.kind === 'nfo')
  const hasPoster = Boolean(resolvedPoster.value)
  const hasBackdrop = Boolean(props.backdropUrl)
  const hasLogo = Boolean(props.logoUrl && !logoFailed.value)
  return [
    { label: 'NFO', ok: hasNfo },
    { label: props.labels.poster || 'Poster', ok: hasPoster },
    { label: props.labels.backdrop || '背景', ok: hasBackdrop },
    { label: 'Logo', ok: hasLogo },
  ]
})
</script>

<template>
  <InspectorHero :poster="resolvedPoster" :backdrop="backdropUrl || ''">
    <template #top>
      <button
        type="button"
        class="hero-mobile-back"
        :title="labels.backToList || '返回列表'"
        @click="emit('close')"
      >
        ‹ {{ labels.backToList || '返回列表' }}
      </button>
    </template>
    <div class="hero-main-group">
      <div class="title-cluster">
        <div class="title-field">
          <img
            v-if="showClearLogo"
            :src="logoUrl"
            :alt="draft.title || item.titleHint"
            class="hero-clearlogo"
            @error="logoFailed = true"
          />
          <h1 v-else-if="!isEditing" class="main-title">{{ draft.title || item.titleHint }}</h1>
          <input v-else v-model="draft.title" type="text" class="edit-title-input" :aria-label="labels.movieTitle" :placeholder="labels.titlePlaceholder" />
          <MovieFieldLock field="title" :field-label="labels.movieTitle || 'Title'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
        </div>
        <div v-if="isEditing || draft.originalTitle || draft.lockedFields.includes('originalTitle')" class="title-field">
          <h2 v-if="!isEditing" class="sub-title">{{ draft.originalTitle || '—' }}</h2>
          <input v-else v-model="draft.originalTitle" type="text" class="edit-subtitle-input" :aria-label="labels.movieOriginalTitle" :placeholder="labels.origTitlePlaceholder" />
          <MovieFieldLock field="originalTitle" :field-label="labels.movieOriginalTitle || 'Original title'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
        </div>
      </div>

      <!-- Metadata Strip -->
      <div class="meta-strip">
        <div class="meta-left-group">
          <span class="meta-item font-code">{{ draft.year ?? '—' }}</span>
          <span class="meta-dot"></span>
          <span class="meta-item">{{ formatRuntime(draft.runtimeMinutes) }}</span>

          <template v-if="draft.contentRating">
            <span class="meta-dot"></span>
            <span class="spec-pill font-code">{{ draft.contentRating }}</span>
          </template>
        </div>

        <!-- Rating Box on the right -->
        <div v-if="draft.rating !== null" class="rating-badge">
          <span class="star-score">★ {{ typeof draft.rating === 'number' ? draft.rating.toFixed(1) : draft.rating }}</span>
          <span class="score-denom">/10</span>
          <span v-if="draft.votes !== null" class="vote-count">({{ draft.votes }})</span>
          <span class="provider-tag">TMDb</span>
        </div>
      </div>

      <!-- Spec Pills Row (High-Density Tech Tags) -->
      <TechSpecGrid v-if="techSpecs.length" :specs="techSpecs" />
      <p v-else class="tech-unavailable font-code">
        {{ inspectionLoading ? labels.inspectingMedia : (inspection?.probeError || labels.mediaInfoUnavailable) }}
      </p>

      <!-- Hero Actions (Direction A) -->
      <div class="hero-actions" :class="{ 'hero-actions--editing': isEditing }">
        <button
          v-if="!isEditing"
          type="button"
          :class="['hero-btn', primaryAction ? 'hero-btn--primary' : 'hero-btn--glass']"
          :disabled="!isWritable || mutationsBlocked || isSaving"
          @click="emit('scrape')"
        >
          {{ labels.scrape || '刮削匹配' }}
        </button>
        <button
          v-if="!isEditing"
          type="button"
          class="hero-btn hero-btn--glass"
          :disabled="!isWritable || mutationsBlocked || isSaving"
          @click="emit('toggleEdit')"
        >
          {{ labels.edit || '编辑' }}
        </button>
        <template v-else>
          <button
            type="button"
            :class="['hero-btn', primaryAction ? 'hero-btn--primary' : 'hero-btn--glass']"
            :disabled="!isWritable || mutationsBlocked || isSaving"
            @click="emit('saveEdit')"
          >
            {{ isSaving ? (labels.saving || '保存中...') : (labels.saveAndWriteNfo || '保存并写入 NFO') }}
          </button>
          <button
            type="button"
            class="hero-btn hero-btn--glass"
            :disabled="isSaving"
            @click="emit('cancelEdit')"
          >
            {{ labels.cancel || '取消' }}
          </button>
        </template>
      </div>
    </div>

    <template #aside>
      <HeroAssetStatus :items="assetHealth" :label="labels.assetStatus" />
    </template>
  </InspectorHero>
</template>

<style scoped>
.title-field {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
  min-width: 0;
  width: 100%;
  max-width: 100%;
}
.title-field input {
  max-width: 100%;
  box-sizing: border-box;
}

.tech-unavailable {
  margin: 0;
  color: var(--outline, #908fa0);
  font-size: 11px;
}

.hero-main-group {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  max-width: 46rem;
  flex: 1;
}

.title-cluster {
  display: flex;
  align-items: flex-start;
  flex-direction: column;
  gap: 4px;
  flex-wrap: wrap;
  width: 100%;
}

.hero-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 12px;
}

.hero-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 8px 15px;
  border-radius: var(--radius-md);
  font-size: 13px;
  font-weight: 600;
  border: 1px solid transparent;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, opacity 0.15s ease;
  white-space: nowrap;
}

.hero-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.hero-btn--primary {
  background: var(--primary);
  color: var(--on-primary);
}

.hero-btn--primary:hover:not(:disabled) {
  background: var(--primary-fixed);
}

.hero-btn--glass {
  background: rgba(255, 255, 255, 0.1);
  border-color: rgba(255, 255, 255, 0.14);
  color: var(--on-surface);
  backdrop-filter: blur(8px);
}

.hero-btn--glass:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.16);
}

.hero-mobile-back {
  display: none;
  position: absolute;
  top: 12px;
  left: 12px;
  z-index: 3;
  padding: 6px 12px;
  border-radius: var(--radius-full);
  background: rgba(13, 15, 21, 0.55);
  border: 1px solid rgba(255, 255, 255, 0.16);
  color: #fff;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  backdrop-filter: blur(8px);
}

@media (max-width: 760px) {
  .hero-mobile-back {
    display: inline-flex;
    align-items: center;
  }
}

.hero-clearlogo {
  display: block;
  max-width: min(360px, 100%);
  max-height: 84px;
  width: auto;
  height: auto;
  object-fit: contain;
  object-position: left bottom;
  filter: drop-shadow(0 4px 16px rgba(0, 0, 0, 0.55));
}

.main-title {
  overflow-wrap: anywhere;
  font-family: var(--font-display);
  font-size: clamp(28px, 3.2vw, 42px);
  font-weight: 700;
  color: var(--on-surface);
  margin: 0;
  line-height: 1.08;
  letter-spacing: -0.02em;
}

.sub-title {
  font-size: 15px;
  font-weight: 400;
  letter-spacing: 0.08em;
  color: var(--on-surface-variant, #c7c4d7);
  margin: 0;
}

.edit-title-input {
  font-size: 18px;
  font-weight: 700;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  padding: 4px 10px;
  width: min(280px, 100%);
  flex: 1 1 180px;
  min-width: 0;
}

.edit-subtitle-input {
  font-size: 13px;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface-variant, #c7c4d7);
  padding: 4px 10px;
  width: min(220px, 100%);
  flex: 1 1 160px;
  min-width: 0;
}

.meta-strip {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 8px;
  font-size: 12px;
  color: var(--on-surface-variant, #c7c4d7);
  flex-wrap: wrap;
}

.meta-left-group {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.meta-dot {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: var(--outline-variant, #464554);
}

.rating-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  background: var(--surface-container-low, #151b2d);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  font-size: 11px;
}

.star-score {
  color: #f59e0b;
  font-weight: 700;
}

.score-denom {
  color: var(--outline, #908fa0);
  font-size: 10px;
}

.vote-count {
  color: var(--outline, #908fa0);
  font-size: 10px;
}

.provider-tag {
  background: #01b4e4;
  color: #ffffff;
  font-size: 9px;
  font-weight: 700;
  padding: 1px 4px;
  border-radius: 2px;
  margin-left: 2px;
  font-family: var(--font-data);
}

@media (max-width: 760px) {
  .hero-actions--editing { display: none; }
  .inspector-hero:not(.illustrated) .hero-mobile-back { position: static; align-self: flex-start; margin-bottom: 12px; }
}

@media (max-width: 768px) { .main-title { font-size: 32px; } }
</style>
