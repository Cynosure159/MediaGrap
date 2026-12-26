<script setup lang="ts">
import { computed } from 'vue'
import InspectorHero from './InspectorHero.vue'
import TechSpecGrid from './TechSpecGrid.vue'
import MovieFieldLock from './MovieFieldLock.vue'
import type { MediaInspection, TVEpisode, TVSelection, TVShowDetail } from '@/api/types'

const props = withDefaults(defineProps<{
  selection: TVSelection | null
  detail: TVShowDetail
  saving: boolean
  backdropUrl?: string
  isEditing: boolean
  resolvedPosterUrl: string
  selectedUnitTitle: string
  selectedUnitEpisode: TVEpisode | null
  selectedUnitSeasonEpisodes: TVEpisode[]
  inspection?: MediaInspection | null
  inspectionLoading?: boolean
  inspectionError?: string | null
  lockedFields?: string[]
  labels: Record<string, string>
}>(), {
  inspection: null,
  inspectionLoading: false,
  inspectionError: null,
  lockedFields: () => [],
})

const emit = defineEmits<{ toggleLock: [field: string] }>()

const title = defineModel<string>('title', { required: true })
const metadata = computed(() => props.detail.metadata)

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
  return episode && metadata.value.episodes?.find(item =>
    item.seasonNumber === episode.seasonNumber && item.episodeNumber === episode.episodeStart)
})
</script>

<template>
  <InspectorHero :poster="resolvedPosterUrl" :backdrop="backdropUrl || ''">
    <div class="hero-main-group">
      <slot name="back" />
      <p v-if="selection && selection.kind !== 'show'" class="unit-path">
        {{ metadata.title || detail.show.titleHint }} / {{ seasonName(selection.seasonNumber) }}<template v-if="selectedUnitEpisode"> / {{ formatEpisodeCode(selectedUnitEpisode) }}</template>
      </p>
      <div class="title-cluster">
        <template v-if="!isEditing">
          <h1 class="main-title">{{ selectedUnitTitle }}</h1>
          <p v-if="selection?.kind === 'show' && metadata.originalTitle && metadata.originalTitle !== (metadata.title || detail.show.titleHint) && metadata.originalTitle !== selectedUnitTitle" class="sub-title">
            {{ metadata.originalTitle }}
          </p>
        </template>
        <template v-else>
          <div class="title-input-row"><input v-model="title" type="text" class="edit-title-input" :disabled="saving" :aria-label="labels.titlePlaceholder" :placeholder="labels.titlePlaceholder" required /><MovieFieldLock field="title" :field-label="labels.titlePlaceholder || 'Title'" :locked-fields="lockedFields" :disabled="!isEditing" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
        </template>
      </div>

      <div class="meta-strip">
        <div class="meta-left-group">
          <span class="meta-item font-code">{{ selectedUnitEpisode ? formatEpisodeCode(selectedUnitEpisode) : (metadata.year ?? detail.show.yearHint ?? labels.tvSeries) }}</span>
          <span class="meta-dot"></span>
          <span v-if="selection?.kind === 'show'" class="spec-pill font-code">{{ detail.show.seasonCount }} {{ labels.seasons }}</span>
          <span v-if="!selectedUnitEpisode" class="spec-pill font-code">{{ selection?.kind === 'season' ? selectedUnitSeasonEpisodes.length : detail.show.episodeCount }} {{ labels.episodes }}</span>

          <span v-if="episodeMetadata?.airDate" class="spec-pill font-code">{{ episodeMetadata.airDate }}</span>
          <span v-if="episodeMetadata?.runtimeMinutes" class="spec-pill font-code">{{ episodeMetadata.runtimeMinutes }} {{ labels.runtimeMinutes }}</span>
          <template v-if="metadata.status && !selectedUnitEpisode">
            <span class="meta-dot"></span>
            <span class="spec-pill font-code">{{ metadata.status }}</span>
          </template>
        </div>

        <div v-if="metadata.rating != null && !selectedUnitEpisode" class="rating-badge">
          <span class="star-score">★ {{ typeof metadata.rating === 'number' ? metadata.rating.toFixed(1) : metadata.rating }}</span>
          <span class="score-denom">/10</span>
          <span v-if="metadata.votes != null" class="vote-count">({{ metadata.votes }})</span>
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

.title-input-row { display: flex; align-items: center; gap: 8px; }
.title-input-row > input { flex: 1; min-width: 0; }

.title-cluster {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.main-title {
  overflow-wrap: anywhere;
  font-size: clamp(24px, 2.8vw, 38px);
  font-family: var(--font-display);
  font-weight: 700;
  color: var(--on-surface);
  line-height: 1.15;
  letter-spacing: -0.02em;
  margin: 0;
  text-shadow: 0 1px 12px color-mix(in srgb, var(--surface-base) 65%, transparent);
}

.sub-title {
  font-size: 14px;
  font-weight: 400;
  line-height: 1.35;
  letter-spacing: 0.02em;
  color: var(--on-surface-variant, #c7c4d7);
  margin: 0;
}

.edit-title-input {
  box-sizing: border-box;
  font-size: 20px;
  font-weight: 700;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  padding: 6px 10px;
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
@media (max-width: 760px) { .main-title { font-size: clamp(22px, 5.8vw, 28px); } }
</style>
