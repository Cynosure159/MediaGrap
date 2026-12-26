<script setup lang="ts">
import { formatFileSize } from './formatFileSize'
import RenamePlanner from './RenamePlanner.vue'
import type { MediaInspection, MediaItem } from '@/api/types'

const props = withDefaults(defineProps<{
  item: MediaItem
  labels: Record<string, string>
  inspection?: MediaInspection | null
  inspectionLoading?: boolean
  inspectionError?: string | null
  csrfToken?: string
  disabled?: boolean
  readOnly?: boolean
  scanRevision?: number
}>(), { csrfToken: '' })

function warningLabel(warning: string): string {
  return props.labels[`audit_${warning}`] || warning.replaceAll('_', ' ')
}

function formatModifiedAt(value: string): string {
  if (!value) return '—'
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value))
}

function supplementalStatusLabel(status?: string): string {
  if (!status) return props.labels.supplementalNotAssociated || 'No unambiguous supplemental association'
  const key = status.split('_').map((part) => part.charAt(0).toUpperCase() + part.slice(1)).join('')
  return props.labels[`supplemental${key}`] || status
}
</script>

<template>
  <RenamePlanner
    :target="{ kind: 'movie', mediaItemId: item.id }"
    :scope-label="item.relativePath"
    :labels="labels" :csrf-token="csrfToken" :disabled="disabled" :read-only="readOnly" :scan-revision="scanRevision"
  >
    <div v-if="inspectionError" role="alert" class="audit-alert font-code">{{ inspectionError }}</div>

    <div class="structure-card">
      <div class="card-header-bar">
        <span class="header-title">{{ labels.currentFiles || '当前文件与 Sidecar 审计' }}</span>
        <span class="item-count font-code">{{ inspection?.files.length ?? 0 }} {{ labels.files || '个文件' }}</span>
      </div>
      <div v-if="inspectionLoading" class="empty-row">{{ labels.inspectingMedia || '正在探测媒体…' }}</div>
      <div v-else-if="!inspection?.files.length" class="empty-row">{{ labels.fileAuditUnavailable || '无法读取文件审计信息。' }}</div>
      <div v-else class="audit-table-wrap">
        <table class="audit-table">
          <thead><tr><th>{{ labels.type }}</th><th>{{ labels.path }}</th><th>{{ labels.size }}</th><th>{{ labels.mimeType }}</th><th>{{ labels.modifiedAt }}</th><th>{{ labels.permissions }}</th><th>{{ labels.status }}</th></tr></thead>
          <tbody>
            <tr v-for="file in inspection.files" :key="file.relativePath" :class="{ 'audit-row--warning': file.warnings.length }">
              <td><span class="spec-badge font-code">{{ file.kind.toUpperCase() }}</span></td>
              <td class="audit-path font-code" :title="file.relativePath">{{ file.relativePath }}</td>
              <td class="font-code">{{ formatFileSize(file.size) }}</td>
              <td class="font-code">{{ file.mimeType || '—' }}</td>
              <td class="font-code">{{ formatModifiedAt(file.modifiedAt) }}</td>
              <td class="font-code">{{ file.permissions || '—' }}</td>
              <td>
                <span v-if="!file.warnings.length" class="status-ok font-code">{{ labels.valid || '有效' }}</span>
                <template v-else><span v-for="warning in file.warnings" :key="warning" class="warning-chip font-code">{{ warningLabel(warning) }}</span></template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="supplemental-card">
      <div class="card-header-bar">
        <span class="header-title">{{ labels.supplementalFiles || 'Samples & extras (read-only)' }}</span>
        <span class="item-count font-code">{{ inspection?.supplementalFiles?.length ?? 0 }} {{ labels.files || 'files' }}</span>
      </div>
      <div v-if="inspection?.supplementalStatus && inspection.supplementalStatus !== 'ready'" class="supplemental-status font-code">
        {{ supplementalStatusLabel(inspection.supplementalStatus) }}
      </div>
      <div v-if="!inspection?.supplementalFiles?.length && (!inspection?.supplementalStatus || inspection.supplementalStatus === 'ready')" class="empty-row">{{ labels.supplementalNone || 'No samples or extras found.' }}</div>
      <div v-if="inspection?.supplementalFiles?.length" class="audit-table-wrap">
        <table class="audit-table supplemental-table">
          <thead><tr><th>{{ labels.type }}</th><th>{{ labels.path }}</th><th>{{ labels.size }}</th><th>{{ labels.modifiedAt }}</th></tr></thead>
          <tbody>
            <tr v-for="file in inspection.supplementalFiles" :key="file.relativePath">
              <td><span class="spec-badge font-code">{{ file.kind === 'sample' ? (labels.sample || 'Sample') : (labels.extra || 'Extra') }}</span></td>
              <td class="audit-path font-code" :title="file.relativePath">{{ file.relativePath }}</td>
              <td class="font-code">{{ formatFileSize(file.size) }}</td>
              <td class="font-code">{{ formatModifiedAt(file.modifiedAt) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="streams-card">
      <div class="card-header-bar">
        <span class="header-title">{{ labels.mediaStreams || '内嵌媒体流' }}</span>
        <span v-if="inspection?.cached" class="cache-tag font-code">{{ labels.cachedProbe || '已缓存' }}</span>
      </div>
      <div v-if="inspection?.probeStatus !== 'ready'" class="empty-row">{{ inspectionLoading ? labels.inspectingMedia : (inspection?.probeError || labels.mediaInfoUnavailable) }}</div>
      <div v-else class="stream-groups">
        <div class="stream-group">
          <h3>{{ labels.videoStreams || '视频流' }} ({{ inspection.video.length }})</h3>
          <div v-for="stream in inspection.video" :key="stream.index" class="stream-row font-code">
            <span>#{{ stream.index }}</span><span>{{ stream.codec.toUpperCase() }}</span><span>{{ stream.width }}×{{ stream.height }}</span><span v-if="stream.bitDepth">{{ stream.bitDepth }}-bit</span><span v-if="stream.hdr" class="stream-accent">{{ stream.hdr }}</span><span v-if="stream.language">{{ stream.language }}</span>
          </div>
        </div>
        <div class="stream-group">
          <h3>{{ labels.audioStreams || '音频流' }} ({{ inspection.audio.length }})</h3>
          <div v-for="stream in inspection.audio" :key="stream.index" class="stream-row font-code">
            <span>#{{ stream.index }}</span><span>{{ stream.codec.toUpperCase() }}</span><span>{{ stream.channelLayout || `${stream.channels} ch` }}</span><span v-if="stream.language">{{ stream.language }}</span><span v-if="stream.title">{{ stream.title }}</span>
          </div>
        </div>
        <div class="stream-group">
          <h3>{{ labels.subtitleStreams || '字幕流' }} ({{ inspection.subtitles.length }})</h3>
          <div v-if="!inspection.subtitles.length" class="stream-empty">{{ labels.noEmbeddedSubtitles || '未发现内嵌字幕轨。' }}</div>
          <div v-for="stream in inspection.subtitles" :key="stream.index" class="stream-row font-code">
            <span>#{{ stream.index }}</span><span>{{ stream.codec.toUpperCase() }}</span><span>{{ stream.language || labels.languageUnknown }}</span><span v-if="stream.title">{{ stream.title }}</span>
          </div>
        </div>
      </div>
    </div>
  </RenamePlanner>
</template>

<style scoped>
.empty-row, .stream-empty { color: var(--on-surface-variant); font-size: 11px; }
.cache-tag { color: var(--secondary); border: 1px solid var(--outline-variant); border-radius: 4px; padding: 2px 6px; font-size: 9px; }
.audit-alert { color: var(--error); font-size: .8125rem; }
.structure-card, .supplemental-card, .streams-card { overflow: hidden; border: 1px solid var(--outline-variant); border-radius: var(--radius-md, 0.375rem); background: var(--surface-container); }
.supplemental-status { padding: 10px 12px; color: var(--tertiary); font-size: 10px; }
.card-header-bar { display: flex; align-items: center; justify-content: space-between; padding: 8px 12px; border-bottom: 1px solid var(--outline-variant); background: var(--surface-container-high); }
.header-title { color: var(--on-surface); font-size: 12px; font-weight: 600; }
.item-count, .preset-tag { color: var(--outline); font-size: 10px; }
.empty-row { padding: 12px; }
.audit-table-wrap { overflow-x: auto; }
.audit-table { width: 100%; border-collapse: collapse; font-size: 11px; text-align: left; }
.audit-table th { padding: 6px 8px; background: var(--surface-container-low); color: var(--outline); font-weight: 600; font-size: 10px; }
.audit-table td { padding: 6px 8px; border-top: 1px solid color-mix(in srgb, var(--outline-variant) 60%, transparent); color: var(--on-surface-variant); }
.audit-row--warning { border-left: 2px solid var(--tertiary); }
.audit-path { min-width: 200px; max-width: 400px; overflow: hidden; color: var(--on-surface) !important; text-overflow: ellipsis; white-space: nowrap; }
.status-ok { color: var(--secondary); font-size: 10px; }
.warning-chip { display: inline-block; margin: 1px 3px 1px 0; border: 1px solid color-mix(in srgb, var(--tertiary) 35%, transparent); border-radius: 3px; padding: 1px 4px; color: var(--tertiary); font-size: 9px; }
.stream-groups { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 1px; background: var(--outline-variant); }
.stream-group { min-width: 0; padding: 8px 10px; background: var(--surface-container); }
.stream-group h3 { margin: 0 0 4px; color: var(--on-surface); font-size: 10px; text-transform: uppercase; font-weight: 700; }
.stream-row { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; border-radius: 3px; padding: 4px 6px; background: var(--surface-container-low); color: var(--on-surface-variant); font-size: 10px; }
.stream-accent { color: var(--tertiary); }
@media (max-width: 900px) { .stream-groups { grid-template-columns: 1fr; } }
</style>
