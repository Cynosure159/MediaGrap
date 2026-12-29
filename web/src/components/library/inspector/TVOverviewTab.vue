<script setup lang="ts">
import { formatFileSize } from "./formatFileSize"
import { computed } from 'vue'
import type { TVEditFields, MediaInspection, TVShowDetail, TVEpisode, TVSelection } from '@/api/types'
import MovieFieldLock from './MovieFieldLock.vue'

const props = withDefaults(defineProps<{
  selection: TVSelection | null
  detail: TVShowDetail
  draft: TVEditFields & { lockedFields: string[] }
  saving: boolean
  isEditing: boolean
  selectedUnitEpisode: TVEpisode | null
  selectedUnitSeasonEpisodes: TVEpisode[]
  selectedUnitPath: string
  selectedUnitSize: number
  seasonsMap: Map<number, TVEpisode[]>
  selectedEpisodeId: number | null
  inspection?: MediaInspection | null
  inspectionLoading?: boolean
  inspectionError?: string | null
  labels: Record<string, string>
  locksDisabled?: boolean
}>(), {
  inspection: null,
  inspectionLoading: false,
  inspectionError: null,
  locksDisabled: false,
})

const emit = defineEmits<{
  (e: 'update:overview', value: string): void
  (e: 'update:selectedEpisodeId', id: number): void
  (e: 'selectEpisode', episode: TVEpisode): void
  (e: 'toggleLock', field: string): void
}>()

const metadata = computed(() => props.detail.metadata)
const lockedFields = computed(() => props.draft.lockedFields || [])
const overview = computed({
  get: () => props.draft.overview,
  set: (value: string) => emit('update:overview', value),
})

function formatEpisodeCode(ep: TVEpisode): string {
  const s = String(ep.seasonNumber).padStart(2, '0')
  const e = String(ep.episodeStart).padStart(2, '0')
  return `S${s}E${e}`
}

function episodeTitle(ep: TVEpisode): string {
  const remote = metadata.value.episodes?.find(
    item => item.seasonNumber === ep.seasonNumber && item.episodeNumber === ep.episodeStart
  )
  return remote?.title || ep.titleHint || ep.relativePath.split('/').pop() || ''
}

function seasonName(number: number) {
  return (props.labels.seasonFormat || 'Season {n}').replace('{n}', String(number))
}

function nfoState(ep: TVEpisode): string {
  return ep.sidecars.some(sidecar => sidecar.kind === 'nfo' && sidecar.valid !== false) ? (props.labels.nfoFound || 'NFO Present') : (props.labels.nfoMissing || 'NFO Missing')
}

const streamSummary = computed(() => {
  const values: string[] = []
  const video = props.inspection?.video[0]
  const audio = props.inspection?.audio[0]
  if (video) values.push(`Video: ${video.width}×${video.height} ${video.codec.toUpperCase()}`)
  if (audio) values.push(`Audio: ${audio.codec.toUpperCase()} ${audio.channelLayout || `${audio.channels} ch`}`)
  return values.join(' • ')
})
</script>

<template>
  <section class="overview-view">
    <!-- Seasons & Episodes Section -->
    <div v-if="selection?.kind !== 'episode' && !isEditing" class="seasons-container">
      <div class="seasons-header-title">
        <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
          <path d="M4 6H2v14c0 1.1.9 2 2 2h14v-2H4V6zm16-4H8c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm0 14H8V4h12v12z"/>
        </svg>
        <h2>{{ labels.episodesAndSeasons || 'Seasons & Episodes' }}</h2>
      </div>

      <section
        v-for="[seasonNum, episodes] in (selection?.kind === 'season' ? [[selection.seasonNumber, selectedUnitSeasonEpisodes]] : seasonsMap)"
        :key="seasonNum"
        class="season-card"
      >
        <header class="season-header">
          <div class="season-title-box">
            <span class="season-badge">{{ seasonName(Number(seasonNum)) }}</span>
            <span class="season-count">{{ episodes.length }} {{ labels.episodesCount }}</span>
          </div>
          <span class="spec-pill font-code">{{ metadata.provider === 'tmdb' ? labels.metadataReady : metadata.provider === 'nfo' ? labels.metadataFromNfo : labels.metadataEmpty }}</span>
        </header>

        <table class="episode-table">
          <thead>
            <tr>
              <th class="col-code">{{ labels.code }}</th>
              <th class="col-title">{{ labels.titleAndPath }}</th>
              <th class="col-res">{{ labels.resolutionLabel }}</th>
              <th class="col-status">{{ labels.nfo }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="ep in episodes"
              :key="ep.id"
              class="ep-row"
              :class="{ 'ep-row--active': selectedEpisodeId === ep.id }"
              @click="emit('update:selectedEpisodeId', ep.id)"
            >
              <td class="col-code font-code">{{ formatEpisodeCode(ep) }}</td>
              <td class="col-title">
                <button type="button" class="ep-title-main" @click.stop="emit('selectEpisode', ep)">{{ episodeTitle(ep) }}</button>
                <div class="ep-path font-code" :title="ep.relativePath"><span class="ep-directory">{{ ep.relativePath.slice(0, ep.relativePath.lastIndexOf('/') + 1) }}</span>{{ ep.relativePath.split('/').pop() }}</div>
              </td>
              <td class="col-res">
                <span class="spec-badge font-code">{{ labels.unknownValue }}</span>
              </td>
              <td class="col-status">
                <span class="dot" :class="ep.sidecars.some(sidecar => sidecar.kind === 'nfo' && sidecar.valid !== false) ? 'dot-ok' : 'dot-off'" :title="nfoState(ep)"></span>
              </td>
            </tr>
          </tbody>
        </table>
      </section>
    </div>

    <div class="overview-body-layout">
      <div class="details-container">
        <div v-if="!selectedUnitEpisode && !isEditing" class="meta-blocks-grid">
          <div class="meta-card">
            <div class="card-label-with-lock"><span class="card-label-caps">{{ labels.releaseDate || '首播年份' }}</span><MovieFieldLock field="year" :field-label="labels.releaseDate || 'Year'" :locked-fields="lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
            <div class="meta-val font-code">
              {{ metadata.year ?? detail.show.yearHint ?? '—' }}
            </div>
          </div>

          <div class="meta-card">
            <div class="card-label-with-lock"><span class="card-label-caps">{{ labels.genres || '类型' }}</span><MovieFieldLock field="genres" :field-label="labels.genres || 'Genres'" :locked-fields="lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
            <div class="genres-pills-list">
              <span v-for="g in metadata.genres" :key="g" class="genre-tag-pill">
                {{ g }}
              </span>
              <span v-if="!metadata.genres?.length" class="genre-empty-hint">
                {{ labels.noGenres || '暂无分类' }}
              </span>
            </div>
          </div>

          <div class="meta-card">
            <div class="card-label-with-lock"><span class="card-label-caps">NETWORK / 平台</span><MovieFieldLock field="network" field-label="Network" :locked-fields="lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
            <div class="meta-val meta-val-highlight">
              {{ metadata.network || '—' }}
            </div>
          </div>

          <div class="meta-card">
            <div class="card-label-with-lock"><span class="card-label-caps">STATUS / 连载状态</span><MovieFieldLock field="status" field-label="Status" :locked-fields="lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
            <div class="meta-val">
              {{ metadata.status || '—' }}
            </div>
          </div>

          <div class="meta-card meta-card-full">
            <span class="card-label-caps">STORAGE PATH / 目录路径</span>
            <div class="meta-val font-code" :title="selectedUnitPath">
              {{ selectedUnitPath }}
            </div>
          </div>
        </div>

        <div class="plot-card">
          <div class="plot-box">
            <div class="plot-header">
            <div class="plot-header-title"><span class="card-label-caps">{{ labels.plotSummary || '剧情简介' }}</span><MovieFieldLock field="overview" :field-label="labels.plotSummary || 'Overview'" :locked-fields="lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" /></div>
            </div>
            <p v-if="!isEditing" class="plot-paragraph">
              {{ draft.overview || labels.noOverview || '暂无剧情简介。' }}
            </p>
            <textarea
              v-else
              v-model="overview"
              :aria-label="labels.plotSummary"
              :disabled="saving"
              class="plot-textarea"
              rows="4"
              :placeholder="labels.enterPlot || '输入电视剧剧情简介...'"
            ></textarea>
          </div>
        </div>

        <div class="file-info-card">
          <div class="file-icon-box">
            <svg viewBox="0 0 24 24" fill="currentColor" width="18" height="18">
              <path d="M14 2H6c-1.1 0-1.99.9-1.99 2L4 20c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8l-6-6zm2 16H8v-2h8v2zm0-4H8v-2h8v2zm-3-5V3.5L18.5 9H13z"/>
            </svg>
          </div>
          <div class="file-details">
            <p class="file-path font-code" :title="selectedUnitPath">{{ selectedUnitPath }}</p>
            <div class="file-specs">
              <span class="dot dot-ok"></span>
              <span class="status-txt">{{ selectedUnitEpisode ? formatEpisodeCode(selectedUnitEpisode) : (selection?.kind === 'season' ? `${selectedUnitSeasonEpisodes.length} ${labels.episodes}` : `${detail.show.seasonCount} ${labels.seasons} · ${detail.show.episodeCount} ${labels.episodes}`) }}</span>
              <span class="meta-sep">|</span>
              <span class="stream-summary font-code">{{ streamSummary || (inspectionLoading ? labels.inspectingMedia : (inspectionError || inspection?.probeError || labels.mediaInfoUnavailable)) }}</span>
            </div>
          </div>
          <div class="file-size-divider"></div>
          <div class="file-size-box">
            <span class="size-val font-code">{{ formatFileSize(selectedUnitSize) }}</span>
            <span class="size-lbl font-code">{{ labels.fileSize || 'TOTAL SIZE' }}</span>
          </div>
        </div>
      </div>
    </div>

  </section>
</template>

<style scoped>
.overview-view {
  position: relative;
  z-index: 1;
  display: flex;
  flex-direction: column;
  gap: 20px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  overflow-x: clip;
  flex-shrink: 0;
}

.overview-body-layout,
.seasons-container {
  position: relative;
  z-index: 1;
}

.overview-body-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 20px;
  padding: 20px 24px 0;
}

.seasons-container {
  padding: 0 24px 28px;
}

.details-container {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  overflow: hidden;
}

.meta-blocks-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 0 20px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
}

.meta-card {
  border-bottom: 1px solid var(--border-subtle);
  padding: 9px 2px;
  min-height: 46px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  overflow: hidden;
}

.meta-card-full {
  grid-column: 1 / -1;
  min-width: 0;
  max-width: 100%;
}

.card-label-caps {
  font-size: 10px;
  font-weight: 700;
  color: var(--primary, #c0c1ff);
  letter-spacing: 0.05em;
}

.meta-val {
  font-size: 13px;
  color: var(--on-surface, #dce1fb);
  overflow-wrap: anywhere;
  max-width: 100%;
}

.meta-val-highlight {
  font-weight: 600;
}

.genres-pills-list {
  display: flex;
  gap: 4px;
  flex-wrap: wrap;
}

.genre-tag-pill {
  background: var(--surface-container-high, #23293c);
  color: var(--on-surface, #dce1fb);
  font-size: 11px;
  padding: 2px 6px;
  border-radius: var(--radius-sm, 0.25rem);
}

.genre-empty-hint {
  font-size: 12px;
  color: var(--outline, #908fa0);
}

.plot-card {
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  padding: 12px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
}

.plot-header {
  margin-bottom: 6px;
}

.plot-paragraph {
  font-size: 13px;
  line-height: 1.6;
  color: var(--on-surface, #dce1fb);
  margin: 0;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.plot-textarea {
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  padding: 8px;
  font-size: 13px;
  line-height: 1.5;
  resize: vertical;
}

.file-info-card {
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  padding: 10px 14px;
  display: flex;
  align-items: center;
  gap: 12px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  overflow: hidden;
}

.file-icon-box {
  color: var(--primary, #c0c1ff);
  display: flex;
  align-items: center;
  flex-shrink: 0;
}

.file-details {
  flex: 1;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.file-path {
  font-size: 12px;
  color: var(--on-surface, #dce1fb);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  margin: 0;
}

.file-specs {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
}

.status-txt {
  color: var(--on-surface-variant, #c7c4d7);
}

.meta-sep {
  color: var(--outline-variant, #2e3447);
}

.stream-summary {
  color: var(--outline, #908fa0);
}

.file-size-divider {
  width: 1px;
  height: 28px;
  background: var(--outline-variant, #2e3447);
}

.file-size-box {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 1px;
}

.size-val {
  font-size: 13px;
  font-weight: 700;
  color: var(--on-surface, #dce1fb);
}

.size-lbl {
  font-size: 9px;
  color: var(--outline, #908fa0);
}

.seasons-container {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.seasons-header-title {
  display: flex;
  align-items: center;
  gap: 8px;
}

.seasons-header-title h2 {
  font-size: 16px;
  font-weight: 700;
  color: var(--on-surface, #dce1fb);
  margin: 0;
}

.season-card {
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-lg, 0.5rem);
  overflow: hidden;
}

.season-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  background: var(--surface-container-high, #23293c);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
}

.season-title-box {
  display: flex;
  align-items: center;
  gap: 8px;
}

.season-badge {
  font-size: 13px;
  font-weight: 700;
  color: var(--primary, #c0c1ff);
}

.season-count {
  font-size: 11px;
  color: var(--outline, #908fa0);
}

.episode-table {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
  font-size: 12px;
}

.episode-table th {
  padding: 8px 12px;
  text-align: left;
  font-size: 10px;
  font-weight: 700;
  color: var(--outline, #908fa0);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
  background: var(--surface-container-low, #151b2d);
}

.episode-table td {
  padding: 8px 12px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.03);
}

.ep-row {
  cursor: pointer;
  transition: background 0.15s ease;
}

.ep-row:hover {
  background: var(--surface-container-high, #23293c);
}

.ep-row--active {
  background: color-mix(in srgb, var(--primary) 14%, transparent) !important;
}

.col-code {
  width: 70px;
  font-weight: 700;
  color: var(--primary, #c0c1ff);
}

.col-title {
  min-width: 0;
}

.ep-title-main {
  overflow-wrap: anywhere;
  font-weight: 600;
  color: var(--on-surface, #dce1fb);
}

.ep-path {
  font-size: 10px;
  color: var(--outline, #908fa0);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 380px;
}

.col-res {
  width: 90px;
}

.col-status {
  width: 40px;
  text-align: center;
}

@media (max-width: 768px) {

  .overview-body-layout {
    grid-template-columns: 1fr;
    gap: 14px;
  }

  .col-code { width: 64px; }
  .col-res { width: 76px; }
  .col-status { width: 40px; }
  .episode-table :is(th, td) { padding-inline: 6px; }
}

@container inspector (max-width: 600px) {
  .meta-blocks-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
}

.ep-title-main { background: transparent; padding: 0; border: 0; font: inherit; text-align: start; color: var(--on-surface); cursor: pointer; }
.card-label-with-lock, .plot-header-title { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
@media (max-width: 760px) { .ep-directory { display: none; } }
</style>
