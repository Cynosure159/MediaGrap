<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import type { MediaVersion, MediaVersionFilter, MediaVersionGroup, MediaVersionTrack } from '@/api/types'
import { formatFileSize } from './inspector/formatFileSize'

const props = defineProps<{
  mediaId: number
  providerId: string
  scanRevision?: number
  csrfToken: string
  labels: Record<string, string>
}>()

const opened = shallowRef(false)
const loading = shallowRef(false)
const saving = shallowRef(false)
const error = shallowRef<string | null>(null)
const group = shallowRef<MediaVersionGroup | null>(null)
const filters = shallowRef<MediaVersionFilter[]>([])
const activeFilterId = shallowRef<number | null>(null)
const hasChineseAudio = shallowRef(false)
const missingChineseSubtitles = shallowRef(false)
const filterName = shallowRef('')
let controller: AbortController | undefined

onBeforeUnmount(() => controller?.abort())

function clearLoadedData() {
  controller?.abort()
  controller = undefined
  loading.value = false
  group.value = null
  filters.value = []
  error.value = null
}

watch([() => props.mediaId, () => props.providerId], () => {
  clearLoadedData()
  opened.value = false
  activeFilterId.value = null
  hasChineseAudio.value = false
  missingChineseSubtitles.value = false
  filterName.value = ''
})

watch(() => props.scanRevision, () => {
  if (!opened.value) return
  clearLoadedData()
  void open()
})

const activeFilter = computed<Pick<MediaVersionFilter, 'hasChineseAudio' | 'missingChineseSubtitles'> | null>(() => {
  if (!hasChineseAudio.value && !missingChineseSubtitles.value) return null
  return {
    hasChineseAudio: hasChineseAudio.value,
    missingChineseSubtitles: missingChineseSubtitles.value,
  }
})

function hasChineseTrack(tracks: MediaVersionTrack[]) {
  return tracks.some(track => track.languageStatus === 'known' && ['zh', 'zho', 'chi', 'cmn', 'yue'].includes(track.language.toLowerCase()))
}

function matches(version: MediaVersion) {
  const filter = activeFilter.value
  if (!filter) return true
  if (filter.hasChineseAudio && !hasChineseTrack(version.technical.audio)) return false
  if (filter.missingChineseSubtitles && hasChineseTrack(version.technical.subtitles)) return false
  return true
}

const visibleVersions = computed(() => group.value?.versions.filter(matches) ?? [])

function label(key: string, fallback: string) {
  return props.labels[key] || fallback
}

function statusLabel(status: string) {
  switch (status) {
    case 'ready': return label('versionStatusReady', 'Ready')
    case 'unavailable': return label('versionStatusUnavailable', 'Unavailable')
    case 'failed': return label('versionStatusFailed', 'Failed')
    case 'unprobed': return label('versionStatusUnprobed', 'Unprobed')
    default: return label('versionStatusUnknown', 'Unknown')
  }
}

function valueLabel(value: string) {
  return value === 'unknown' ? label('versionUnknown', 'Unknown') : value
}

async function open() {
  opened.value = true
  if (group.value || loading.value) return
  if (typeof api.mediaVersionGroup !== 'function') {
    error.value = label('versionCompareUnavailable', 'Version comparison is unavailable.')
    return
  }
  loading.value = true
  error.value = null
  controller?.abort()
  const requestController = new AbortController()
  controller = requestController
  try {
    const [result, saved] = await Promise.all([
      api.mediaVersionGroup(props.mediaId, {}, requestController.signal),
      typeof api.mediaVersionFilters === 'function' ? api.mediaVersionFilters(requestController.signal) : Promise.resolve({ items: [] }),
    ])
    if (requestController.signal.aborted || controller !== requestController) return
    group.value = result
    filters.value = saved.items || []
  } catch (caught) {
    if (!requestController.signal.aborted && controller === requestController) error.value = caught instanceof Error ? caught.message : label('versionCompareError', 'Unable to compare versions.')
  } finally {
    if (!requestController.signal.aborted && controller === requestController) loading.value = false
  }
}

function chooseFilter(filter: MediaVersionFilter | null) {
  activeFilterId.value = filter?.id ?? null
  hasChineseAudio.value = filter?.hasChineseAudio ?? false
  missingChineseSubtitles.value = filter?.missingChineseSubtitles ?? false
}

function chooseQuickFilter(kind: 'audio' | 'subtitles' | 'all') {
  activeFilterId.value = null
  hasChineseAudio.value = kind === 'audio'
  missingChineseSubtitles.value = kind === 'subtitles'
}

async function saveFilter() {
  if (saving.value || !filterName.value.trim() || !activeFilter.value || typeof api.saveMediaVersionFilter !== 'function') return
  saving.value = true
  error.value = null
  try {
    const saved = await api.saveMediaVersionFilter(props.csrfToken, {
      name: filterName.value.trim(),
      ...activeFilter.value,
    })
    filters.value = [saved, ...filters.value]
    chooseFilter(saved)
    filterName.value = ''
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : label('versionFilterSaveError', 'Unable to save this filter.')
  } finally {
    saving.value = false
  }
}

async function removeFilter() {
  const id = activeFilterId.value
  if (!id || saving.value || typeof api.deleteMediaVersionFilter !== 'function') return
  saving.value = true
  error.value = null
  try {
    await api.deleteMediaVersionFilter(props.csrfToken, id)
    filters.value = filters.value.filter(filter => filter.id !== id)
    chooseQuickFilter('all')
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : label('versionFilterDeleteError', 'Unable to delete this filter.')
  } finally {
    saving.value = false
  }
}

function formatTrack(track: MediaVersionTrack) {
  const language = track.languageStatus === 'known' ? track.language.toUpperCase() : label('versionLanguageUnknown', 'Unknown')
  const source = track.source === 'embedded' ? label('versionEmbedded', 'Embedded') : label('versionExternal', 'External')
  return [source, language, track.codec?.toUpperCase(), track.title, track.path].filter(Boolean).join(' · ')
}

function trackStatus(track: MediaVersionTrack) {
  if (track.languageStatus === 'unprobed') return label('versionUnprobed', 'Unprobed')
  if (track.languageStatus === 'unknown') return label('versionLanguageUnknown', 'Unknown language')
  return ''
}

function attachments(version: MediaVersion) {
  return version.inspection.files.filter(file => file.kind !== 'video')
}

function duplicateReport(version: MediaVersion) {
  return group.value?.duplicateReports.filter(report => report.mediaItemId === version.id || report.otherMediaItemId === version.id) ?? []
}
</script>

<template>
  <section v-if="providerId" class="version-compare-panel card" aria-labelledby="version-compare-title">
    <div class="version-panel-header">
      <div>
        <span class="card-label-caps">{{ label('versionCompareEyebrow', 'VERSIONS') }}</span>
        <h2 id="version-compare-title">{{ label('versionCompareTitle', 'Compare movie versions') }}</h2>
      </div>
      <button v-if="!opened" type="button" class="btn btn-outline" @click="open">
        {{ label('versionCompareOpen', 'Compare versions') }}
      </button>
      <button v-else type="button" class="btn btn-ghost" @click="opened = false">
        {{ label('versionCompareClose', 'Hide') }}
      </button>
    </div>

    <p class="version-panel-note">{{ label('versionCompareReadOnly', 'Comparison is read-only. Every file keeps its own path and attached files.') }}</p>
    <p v-if="error" class="version-panel-error" role="alert">{{ error }}</p>
    <div v-if="opened && loading" class="version-panel-loading" role="status">{{ label('versionCompareLoading', 'Loading versions…') }}</div>

    <template v-if="opened && !loading && group">
      <div class="version-filter-bar">
        <label class="version-filter-label" :for="`version-filter-${mediaId}`">{{ label('versionSavedFilters', 'Saved filters') }}</label>
        <select :id="`version-filter-${mediaId}`" :value="activeFilterId ?? ''" @change="chooseFilter(filters.find(filter => filter.id === Number(($event.target as HTMLSelectElement).value)) || null)">
          <option value="">{{ label('versionFilterAll', 'All versions') }}</option>
          <option v-for="filter in filters" :key="filter.id" :value="filter.id">{{ filter.name }}</option>
        </select>
        <button type="button" class="filter-chip" :class="{ active: hasChineseAudio && !missingChineseSubtitles }" @click="chooseQuickFilter('audio')">{{ label('versionFilterChineseAudio', 'Chinese audio') }}</button>
        <button type="button" class="filter-chip" :class="{ active: missingChineseSubtitles && !hasChineseAudio }" @click="chooseQuickFilter('subtitles')">{{ label('versionFilterMissingChineseSubtitles', 'Missing Chinese subtitles') }}</button>
        <button type="button" class="filter-chip" :class="{ active: !activeFilter }" @click="chooseQuickFilter('all')">{{ label('versionFilterAll', 'All versions') }}</button>
      </div>

      <div class="version-save-filter">
        <input v-model="filterName" type="text" :placeholder="label('versionFilterNamePlaceholder', 'Filter name')" :aria-label="label('versionFilterNamePlaceholder', 'Filter name')" />
        <button type="button" class="btn btn-outline" :disabled="saving || !filterName.trim() || !activeFilter" @click="saveFilter">{{ label('versionFilterSave', 'Save filter') }}</button>
        <button v-if="activeFilterId" type="button" class="btn btn-ghost" :disabled="saving" @click="removeFilter">{{ label('versionFilterDelete', 'Delete') }}</button>
      </div>

      <div class="version-summary-row">
        <span>{{ visibleVersions.length }} / {{ group.versions.length }} {{ label('versionFiles', 'files') }}</span>
        <span class="font-code">{{ group.provider }}:{{ group.providerId }}</span>
      </div>

      <div v-if="group.duplicateReports.length" class="version-duplicate-note" role="status">
        {{ label('versionDuplicateReport', 'Possible duplicates are reported for review only. No files were removed.') }}
      </div>

      <div v-if="!visibleVersions.length" class="version-panel-empty">{{ label('versionFilterEmpty', 'No versions match this filter.') }}</div>
      <div v-else class="version-list">
        <article v-for="version in visibleVersions" :key="version.id" class="version-card">
          <header class="version-card-header">
            <div class="version-path-wrap">
              <span class="version-source-context">
                <span class="version-source-name">{{ version.sourceName || label('versionSourceUnknown', 'Unknown source') }}</span>
                <span class="font-code version-source-root" :title="version.sourceRootPath">{{ version.sourceRootPath }}</span>
              </span>
              <span class="spec-badge font-code">{{ valueLabel(version.technical.resolution) }}</span>
              <strong class="font-code version-path" :title="version.relativePath">{{ version.relativePath }}</strong>
            </div>
            <span class="font-code version-size">{{ formatFileSize(version.fileSize) }}</span>
          </header>
          <div class="version-facts">
            <span>{{ label('versionHdr', 'HDR') }}: <b>{{ valueLabel(version.technical.hdr) }}</b></span>
            <span>{{ label('versionProbe', 'Probe') }}: <b>{{ statusLabel(version.technical.probeStatus) }}</b></span>
            <span v-if="version.duplicateWith.length" class="version-warning">{{ label('versionPossibleDuplicate', 'Possible duplicate') }}</span>
          </div>
          <div class="version-stream-columns">
            <div>
              <h3>{{ label('versionAudio', 'Audio') }} <small>{{ statusLabel(version.technical.audioStatus) }}</small></h3>
              <p v-if="!version.technical.audio.length" class="version-muted">{{ version.technical.audioStatus === 'unprobed' ? label('versionUnprobed', 'Unprobed') : label('versionNone', 'None detected') }}</p>
              <p v-for="(track, index) in version.technical.audio" :key="`audio-${version.id}-${index}`" class="version-track font-code" :title="track.path">{{ formatTrack(track) }}<small v-if="trackStatus(track)">{{ trackStatus(track) }}</small></p>
            </div>
            <div>
              <h3>{{ label('versionSubtitles', 'Subtitles') }} <small>{{ statusLabel(version.technical.subtitleStatus) }}</small></h3>
              <p v-if="!version.technical.subtitles.length" class="version-muted">{{ version.technical.subtitleStatus === 'unprobed' ? label('versionUnprobed', 'Unprobed') : label('versionNone', 'None detected') }}</p>
              <p v-for="(track, index) in version.technical.subtitles" :key="`subtitle-${version.id}-${index}`" class="version-track font-code" :title="track.path">{{ formatTrack(track) }}<small v-if="trackStatus(track)">{{ trackStatus(track) }}</small></p>
            </div>
          </div>
          <details v-if="attachments(version).length" class="version-attachments">
            <summary>{{ label('versionAttachments', 'Attached files') }} ({{ attachments(version).length }})</summary>
            <p v-for="file in attachments(version)" :key="file.relativePath" class="font-code">{{ file.relativePath }} · {{ file.kind }}</p>
          </details>
          <p v-for="report in duplicateReport(version)" :key="`${report.mediaItemId}-${report.otherMediaItemId}`" class="version-duplicate-detail">
            {{ label('versionDuplicateDetail', 'Possible duplicate with') }} #{{ report.mediaItemId === version.id ? report.otherMediaItemId : report.mediaItemId }} · {{ report.reason }}
          </p>
        </article>
      </div>
    </template>
  </section>
</template>

<style scoped>
.font-code { font-family: var(--font-data, monospace); }
.version-compare-panel { display: flex; flex-direction: column; gap: 12px; padding: 14px; }
.version-panel-header, .version-summary-row, .version-filter-bar, .version-save-filter { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.version-panel-header { justify-content: space-between; }
.version-panel-header h2 { margin: 3px 0 0; color: var(--on-surface); font-size: 14px; }
.version-panel-note, .version-panel-loading, .version-panel-empty, .version-muted { margin: 0; color: var(--on-surface-variant); font-size: 11px; }
.version-panel-error { margin: 0; color: var(--error); font-size: 11px; }
.version-filter-label { color: var(--outline); font-size: 10px; font-weight: 700; }
.version-filter-bar select, .version-save-filter input { min-height: 30px; border: 1px solid var(--outline-variant); border-radius: 4px; padding: 4px 8px; background: var(--surface-container-lowest); color: var(--on-surface); font-size: 11px; }
.version-save-filter input { min-width: 150px; flex: 1; }
.filter-chip { min-height: 30px; border: 1px solid var(--outline-variant); border-radius: 999px; padding: 4px 9px; background: transparent; color: var(--on-surface-variant); cursor: pointer; font-size: 10px; }
.filter-chip.active { border-color: var(--primary); background: color-mix(in srgb, var(--primary) 14%, transparent); color: var(--primary); }
.version-summary-row { justify-content: space-between; color: var(--outline); font-size: 10px; }
.version-duplicate-note, .version-duplicate-detail { color: var(--tertiary); font-size: 10px; }
.version-duplicate-note { border: 1px solid color-mix(in srgb, var(--tertiary) 35%, transparent); border-radius: 4px; padding: 7px 9px; }
.version-list { display: grid; grid-template-columns: repeat(auto-fit, minmax(250px, 1fr)); gap: 10px; }
.version-card { min-width: 0; border: 1px solid var(--outline-variant); border-radius: var(--radius-md, 0.375rem); padding: 10px; background: var(--surface-container-low); }
.version-card-header, .version-path-wrap, .version-facts { display: flex; align-items: center; gap: 7px; }
.version-card-header { justify-content: space-between; }
.version-path-wrap { min-width: 0; }
.version-source-context { display: flex; min-width: 0; flex: 1 1 100%; align-items: center; gap: 6px; color: var(--on-surface-variant); font-size: 10px; }
.version-source-name { flex: none; color: var(--secondary); font-weight: 600; }
.version-source-root { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.version-path { min-width: 0; overflow: hidden; color: var(--on-surface); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }
.version-size { flex: none; color: var(--secondary); font-size: 10px; }
.version-facts { flex-wrap: wrap; margin-top: 8px; color: var(--on-surface-variant); font-size: 10px; }
.version-facts b { color: var(--on-surface); font-weight: 500; }
.version-warning { color: var(--tertiary); }
.version-stream-columns { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-top: 10px; }
.version-stream-columns h3 { margin: 0 0 5px; color: var(--outline); font-size: 10px; text-transform: uppercase; }
.version-stream-columns h3 small { color: var(--on-surface-variant); font-weight: 400; text-transform: none; }
.version-track { margin: 3px 0; overflow: hidden; color: var(--on-surface); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.version-track small { display: block; color: var(--tertiary); font-family: inherit; font-size: 9px; }
.version-attachments { margin-top: 8px; color: var(--on-surface-variant); font-size: 10px; }
.version-attachments summary { cursor: pointer; color: var(--secondary); }
.version-attachments p { margin: 4px 0 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 600px) { .version-stream-columns { grid-template-columns: 1fr; } .version-list { grid-template-columns: 1fr; } }
</style>
