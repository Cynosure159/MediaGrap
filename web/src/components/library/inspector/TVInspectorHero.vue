<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import InspectorHero from './InspectorHero.vue'
import TechSpecGrid from './TechSpecGrid.vue'
import type { TVDraft } from './TVOverviewTab.vue'
import type { MediaInspection, TVEpisode, TVSelection, TVShowDetail } from '@/api/types'

const props = withDefaults(defineProps<{
  selection: TVSelection | null
  detail: TVShowDetail
  draft: TVDraft
  backdropUrl?: string
  logoUrl?: string
  isEditing: boolean
  resolvedPosterUrl: string
  selectedUnitTitle: string
  selectedUnitEpisode: TVEpisode | null
  selectedUnitSeasonEpisodes: TVEpisode[]
  inspection?: MediaInspection | null
  inspectionLoading?: boolean
  inspectionError?: string | null
  labels: Record<string, string>
}>(), {
  inspection: null,
  inspectionLoading: false,
  inspectionError: null,
})

function formatEpisodeCode(ep: TVEpisode): string {
  const s = String(ep.seasonNumber).padStart(2, '0')
  const e = String(ep.episodeStart).padStart(2, '0')
  return `S${s}E${e}`
}

function seasonName(number: number) {
  return (props.labels.seasonFormat || 'Season {n}').replace('{n}', String(number))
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

const episodeMetadata = computed(() => {
  const episode = props.selectedUnitEpisode
  return episode && props.draft.episodes.find(item =>
    item.seasonNumber === episode.seasonNumber && item.episodeNumber === episode.episodeStart)
})

const logoFailed = ref(false)
watch(() => props.logoUrl, () => { logoFailed.value = false })
const showClearLogo = computed(() => Boolean(!props.isEditing && props.logoUrl && !logoFailed.value))
</script>

<template>
  <InspectorHero :poster="resolvedPosterUrl" :backdrop="backdropUrl || ''">
    <div class="hero-main-group">
      <slot name="back" />
      <p v-if="selection && selection.kind !== 'show'" class="unit-path">
        {{ draft.title || detail.show.titleHint }} / {{ seasonName(selection.seasonNumber) }}<template v-if="selectedUnitEpisode"> / {{ formatEpisodeCode(selectedUnitEpisode) }}</template>
      </p>
      <div class="title-cluster">
        <template v-if="!isEditing">
          <img
            v-if="showClearLogo"
            :src="logoUrl"
            :alt="selectedUnitTitle"
            class="hero-clearlogo"
            @error="logoFailed = true"
          />
          <h1 v-else class="main-title">{{ selectedUnitTitle }}</h1>
          <h2 v-if="!selectedUnitEpisode && draft.originalTitle && draft.originalTitle !== draft.title" class="sub-title">
            {{ draft.originalTitle }}
          </h2>
        </template>
        <template v-else>
          <input v-model="draft.title" type="text" class="edit-title-input" :placeholder="labels.titlePlaceholder || '电视剧名称'" />
          <input v-model="draft.originalTitle" type="text" class="edit-subtitle-input" :placeholder="labels.origTitlePlaceholder || '原始片名 / 英文名'" />
        </template>
      </div>

      <div class="meta-strip">
        <div class="meta-left-group">
          <span class="meta-item font-code">{{ selectedUnitEpisode ? formatEpisodeCode(selectedUnitEpisode) : (draft.year ?? detail.show.yearHint ?? labels.tvSeries) }}</span>
          <span class="meta-dot"></span>
          <span v-if="selection?.kind === 'show'" class="spec-pill font-code">{{ detail.show.seasonCount }} {{ labels.seasons }}</span>
          <span v-if="!selectedUnitEpisode" class="spec-pill font-code">{{ selection?.kind === 'season' ? selectedUnitSeasonEpisodes.length : detail.show.episodeCount }} {{ labels.episodes }}</span>

          <span v-if="episodeMetadata?.airDate" class="spec-pill font-code">{{ episodeMetadata.airDate }}</span>
          <span v-if="episodeMetadata?.runtimeMinutes" class="spec-pill font-code">{{ episodeMetadata.runtimeMinutes }} {{ labels.runtimeMinutes }}</span>
          <template v-if="draft.status && !selectedUnitEpisode">
            <span class="meta-dot"></span>
            <span class="spec-pill font-code">{{ draft.status }}</span>
          </template>
        </div>

        <div v-if="draft.rating !== null && !selectedUnitEpisode" class="rating-badge">
          <span class="star-score">★ {{ typeof draft.rating === 'number' ? draft.rating.toFixed(1) : draft.rating }}</span>
          <span class="score-denom">/10</span>
          <span v-if="draft.votes !== null" class="vote-count">({{ draft.votes }})</span>
          <span class="provider-tag">TMDb</span>
        </div>
      </div>

      <TechSpecGrid v-if="techSpecs.length" :specs="techSpecs" />
      <p v-else-if="selection?.kind === 'episode'" class="tech-unavailable font-code">
        {{ inspectionLoading ? labels.inspectingMedia : (inspectionError || inspection?.probeError || labels.mediaInfoUnavailable) }}
      </p>
      <slot name="actions" />
    </div>
    <template #aside><slot name="status" /></template>
  </InspectorHero>
</template>

<style scoped>
.hero-main-group {
  display: flex;
  flex-direction: column;
  gap: 12px;
  width: 100%;
  max-width: 46rem;
  min-width: 0;
  flex: 1;
}

.title-cluster {
  display: flex;
  flex-direction: column;
  gap: 4px;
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
  font-size: clamp(28px, 3.2vw, 42px);
  font-family: var(--font-display);
  font-weight: 700;
  color: var(--on-surface);
  line-height: 1.08;
  letter-spacing: -0.02em;
  margin: 0;
}

.sub-title {
  font-size: 15px;
  font-weight: 500;
  letter-spacing: 0.08em;
  color: var(--on-surface-variant, #c7c4d7);
  margin: 0;
}

.edit-title-input {
  font-size: 20px;
  font-weight: 700;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  padding: 6px 10px;
  width: 100%;
}

.edit-subtitle-input {
  font-size: 14px;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface-variant, #c7c4d7);
  padding: 4px 10px;
  width: 100%;
}

.meta-strip {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 8px;
  flex-wrap: wrap;
}

.meta-left-group {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.meta-item {
  font-size: 13px;
  font-weight: 600;
  color: var(--primary, #c0c1ff);
}

.meta-dot {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: var(--outline-variant, #2e3447);
}

.rating-badge {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  background: var(--surface-container-high, #23293c);
  padding: 2px 8px;
  border-radius: var(--radius-sm, 0.25rem);
  font-size: 12px;
}

.star-score {
  color: #ffc107;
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
  background: var(--primary-container, #8083ff);
  color: #ffffff;
  font-size: 9px;
  font-weight: 700;
  padding: 1px 4px;
  border-radius: 2px;
  margin-left: 4px;
}

.unit-path { margin: 0; color: var(--on-surface-variant); font-size: 12px; }
@media (max-width: 768px) { .main-title { font-size: 32px; } }
</style>
