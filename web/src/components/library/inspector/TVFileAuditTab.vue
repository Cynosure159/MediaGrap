<script setup lang="ts">
import { computed } from 'vue'
import type { MediaInspection, TVEpisode, TVSelection } from '@/api/types'
import FileAuditTable from './FileAuditTable.vue'
import RenamePlanner from './RenamePlanner.vue'

const props = withDefaults(defineProps<{
  showId?: number
  episodes: TVEpisode[]
  selection?: TVSelection | null
  inspection: MediaInspection | null
  inspectionLoading: boolean
  inspectionError: string | null
  labels: Record<string, string>
  csrfToken?: string
  disabled?: boolean
  readOnly?: boolean
  scanRevision?: number
}>(), { showId: 0, csrfToken: '' })

const target = computed<TVSelection>(() => props.selection ?? { kind: 'show', showId: props.showId })

function formatEpisodeCode(ep: TVEpisode) {
  const code = 'S' + String(ep.seasonNumber).padStart(2, '0') + 'E' + String(ep.episodeStart).padStart(2, '0')
  return ep.episodeEnd > ep.episodeStart ? code + '–E' + String(ep.episodeEnd).padStart(2, '0') : code
}

const episode = computed(() => {
  const selected = target.value
  if (selected.kind !== 'episode') return null
  return props.episodes.find(ep => ep.id === selected.episodeId && ep.seasonNumber === selected.seasonNumber)
})

const scopeLabel = computed(() => {
  const selected = target.value
  if (selected.kind === 'episode') {
    const code = episode.value ? formatEpisodeCode(episode.value) : '#' + selected.episodeId
    return code + ' · ' + props.labels.scopeSingleEpisode
  }
  const scope = selected.kind === 'show'
    ? props.labels.scopeAllEpisodes
    : props.labels.seasonFormat.replace('{n}', String(selected.seasonNumber))
  return scope + ' · ' + props.labels.renameVideos + ' ' + props.episodes.length
})
</script>

<template>
  <RenamePlanner :target="target" :scope-label="scopeLabel" :labels="labels" :csrf-token="csrfToken"
    :disabled="disabled || !showId || target.showId !== showId || !episodes.length || (target.kind === 'episode' && !episode)"
    :read-only="readOnly" :scan-revision="scanRevision"
  >
    <div class="structure-card">
      <div class="card-header-bar">
        <span class="header-title">{{ episode ? labels.currentFiles : labels.renameVideos }}</span>
        <span class="item-count font-code">{{ episode ? inspection?.files.length ?? 0 : episodes.length }} {{ labels.files }}</span>
      </div>

      <div v-if="episode && inspectionLoading" class="empty-row">{{ labels.inspectingMedia }}</div>
      <div v-else-if="episode && !inspection?.files.length" class="empty-row">{{ inspectionError || labels.fileAuditUnavailable }}</div>
      <FileAuditTable v-else-if="episode && inspection" :files="inspection.files" :labels="labels" />
      <div v-else class="file-audit-list">
        <div v-for="ep in episodes" :key="ep.id" class="audit-item">
          <span class="spec-badge video-badge font-code">{{ formatEpisodeCode(ep) }}</span>
          <span class="audit-path font-code" :title="ep.relativePath">{{ ep.relativePath }}</span>
        </div>
      </div>
    </div>

    <div v-if="episode" class="probe-card">
      <div class="card-header-bar">
        <span class="header-title">{{ labels.mediaStreams || '内嵌媒体流' }}</span>
        <span v-if="inspection?.cached" class="item-count font-code">{{ labels.cachedProbe || '已缓存' }}</span>
      </div>
      <div v-if="inspectionLoading" class="empty-row">{{ labels.inspectingMedia || '正在探测媒体…' }}</div>
      <div v-else-if="inspection?.probeStatus !== 'ready'" class="empty-row">
        {{ inspectionError || inspection?.probeError || labels.mediaInfoUnavailable || 'ffprobe 媒体信息不可用。' }}
      </div>
      <div v-else class="probe-summary font-code">
        <span v-for="stream in inspection.video" :key="`video-${stream.index}`" class="probe-pill">
          {{ labels.video || 'Video' }} {{ stream.codec.toUpperCase() }} {{ stream.width }}×{{ stream.height }}
        </span>
        <span v-for="stream in inspection.audio" :key="`audio-${stream.index}`" class="probe-pill">
          {{ labels.audio || 'Audio' }} {{ stream.codec.toUpperCase() }} {{ stream.channelLayout || `${stream.channels} ch` }}
        </span>
        <span v-if="!inspection.video.length && !inspection.audio.length" class="empty-row">{{ labels.mediaInfoUnavailable || '无媒体流信息。' }}</span>
      </div>
    </div>
  </RenamePlanner>
</template>

<style scoped>
.empty-row {
  padding: 12px;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 11px;
}

.structure-card,
.probe-card {
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.card-header-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 12px;
  background: var(--surface-container-high, #23293c);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
}

.header-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--on-surface, #dce1fb);
  white-space: nowrap;
}

.item-count {
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.file-audit-list {
  padding: 8px 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 280px;
  overflow-y: auto;
}

.audit-item {
  background: var(--surface-container-low, #151b2d);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  padding: 6px 10px;
  display: flex;
  align-items: center;
  gap: 10px;
}

.video-badge {
  background: var(--primary-container, #8083ff) !important;
  color: #ffffff !important;
  border-color: var(--primary-container, #8083ff) !important;
  font-size: 10px;
  padding: 1px 5px;
}

.audit-path {
  flex: 1;
  font-size: 11px;
  color: var(--on-surface, #dce1fb);
  min-width: 0;
  overflow-wrap: anywhere;
}

.probe-summary {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 8px 12px;
}

.probe-pill {
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  padding: 3px 6px;
  background: var(--surface-container-low, #151b2d);
  color: var(--on-surface, #dce1fb);
  font-size: 10px;
}
</style>
