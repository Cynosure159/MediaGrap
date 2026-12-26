<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { useLibrary } from '@/composables/useLibrary'
import MediaCatalog from './MediaCatalog.vue'
import MovieInspector from './MovieInspector.vue'
import TVShowCatalog from './TVShowCatalog.vue'
import TVShowInspector from './TVShowInspector.vue'
import TodoContextBar from './TodoContextBar.vue'
import ScraperModal from './ScraperModal.vue'
import NfoWriteStatus from './NfoWriteStatus.vue'
import { nfoComplete, nfoMessage, nfoResult, retryNfoFile, retryNfoIndex, type NfoReport } from '@/composables/useNfoWrite'
import { RequestError } from '@/api/client'
import { pickConfidentCandidate, showNfoCount } from '@/composables/autoScrapeMatch'
import * as api from '@/api/library'
import type { Candidate, MediaItem, TVSelection, TVShow, CatalogOptions } from '@/api/library'
import type { InspectorTab } from '@/router'
import { useDraftGuard, type DraftGuardInspector } from '@/composables/useDraftGuard'

const props = defineProps<{
  csrfToken: string
  username: string
  labels: Record<string, string>
  mediaKind?: 'movies' | 'shows'
  selectedMovieId?: number | null
  selectedTvSelection?: TVSelection | null
  activeTab?: InspectorTab
  catalogQuery?: string
  catalogOptions?: CatalogOptions
  todoWorkItemId?: number | null
  todoScanId?: number | null
  todoSourceId?: number | null
  todoChangeType?: string
  todoReason?: string
}>()

const emit = defineEmits<{
  toggleLocale: []
  selectMovie: [id: number, tab?: InspectorTab]
  selectTvSelection: [selection: TVSelection, tab?: InspectorTab]
  selectTab: [tab: InspectorTab]
  closeSelection: []
  catalogChange: [query: string, options?: CatalogOptions]
}>()

const defaultCatalogOptions: CatalogOptions = { filter: 'all', sort: 'title' }
function normalizeCatalogOptions(options?: CatalogOptions): CatalogOptions {
  return {
    filter: options?.filter ?? defaultCatalogOptions.filter,
    sort: options?.sort ?? defaultCatalogOptions.sort,
  }
}

const catalogExpanded = shallowRef(false)
const query = shallowRef(props.catalogQuery ?? '')
const catalogOptions = shallowRef<CatalogOptions>(normalizeCatalogOptions(props.catalogOptions))
const submittingScans = shallowRef(false)
const catalogRevision = shallowRef(0)
type CatalogItem = MediaItem | TVShow
const contextScraper = shallowRef<{ item: CatalogItem; initialCandidates?: Candidate[] } | null>(null)
const reports = shallowRef<NfoReport[]>([])
const applyingCandidate = shallowRef(false)
let scrapeGeneration = 0
let disposed = false
onBeforeUnmount(() => { disposed = true; scrapeGeneration++ })

function cancelAutoScrape() {
  scrapeGeneration++
}

function rememberWrite(report: NfoReport, current = true) {
  if (disposed) return
  reports.value = [report, ...reports.value.filter(previous => !nfoComplete(previous.outcome))]
  if (!current) void refreshWrittenItem(report.item)
}

function dismiss(report: NfoReport) {
  reports.value = reports.value.filter(row => row !== report)
}
const movieInspector = shallowRef<InstanceType<typeof MovieInspector> | null>(null)
const tvInspector = shallowRef<InstanceType<typeof TVShowInspector> | null>(null)
const selectedMovieId = computed(() => props.selectedMovieId ?? null)
const selectedTvSelection = computed(() => props.selectedTvSelection ?? null)
const activeTab = computed(() => props.activeTab ?? 'overview')
const hasSelection = computed(() => props.mediaKind === 'shows' ? selectedTvSelection.value !== null : selectedMovieId.value !== null)

watch([() => props.mediaKind, selectedMovieId, selectedTvSelection], () => {
  catalogExpanded.value = false
  // A delayed search must not initiate a write after navigation.
  scrapeGeneration++
  contextScraper.value = null
})

watch(() => props.catalogQuery, (value) => {
  const next = value ?? ''
  if (next !== query.value) {
    query.value = next
    void search(next, catalogOptions.value, false)
  }
})

watch(() => props.catalogOptions, (value) => {
  const next = normalizeCatalogOptions(value)
  if (JSON.stringify(next) !== JSON.stringify(catalogOptions.value)) {
    catalogOptions.value = next
    void search(query.value, next, false)
  }
}, { deep: true })
const { scanning, scanRevision, sourceItems, mediaItems, mediaTotal, mediaLoading, mediaError, mediaHasMore, loadMoreMedia, refreshMedia, refreshTVShows, tvShowItems, jobItems, error, sourcesLoaded, sourcesError, hasSources, refresh, scan: queueScan, confirmEmptyScan } = useLibrary(() => props.csrfToken)
const draftGuard = useDraftGuard(() => (movieInspector.value ?? tvInspector.value) as DraftGuardInspector | null)
const scraperItem = computed(() => {
  const item = contextScraper.value?.item
  if (!item || !('seasonCount' in item)) return item
  return tvShowItems.value.find(show => show.id === item.id)
})
const activeJobs = computed(() => jobItems.value.filter(job => job.state === 'queued' || job.state === 'running'))
// Jobs are listed newest first, so a just-queued job can hide the scan that is
// actually running. Prefer running scans, then any running job, then scans.
const activeJob = computed(() => {
  const jobs = activeJobs.value
  return jobs.find(job => job.kind === 'scan' && job.state === 'running')
    ?? jobs.find(job => job.state === 'running')
    ?? jobs.find(job => job.kind === 'scan')
    ?? jobs[0]
})
const queuedCount = computed(() => activeJobs.value.filter(job => job.state === 'queued').length)
const activeJobCount = computed(() => activeJobs.value.length)
const scanBusy = computed(() => Boolean(scanning?.value) || submittingScans.value)
const emptyScanJob = computed(() => jobItems.value
  .filter(job => job.kind === 'scan' && job.state === 'failed' && job.errorMessage === 'scan_empty_confirmation_required' &&
    sourceItems.value.some(source => source.id === job.sourceId && source.writeBlocked))
  .sort((a, b) => b.id - a.id)[0] ?? null)
const confirmingEmptyScan = shallowRef(false)

async function search(value = '', options?: CatalogOptions, updateRoute = true) {
  query.value = value
  if (options) catalogOptions.value = normalizeCatalogOptions(options)
  if (updateRoute) emit('catalogChange', query.value, catalogOptions.value)
  if (props.mediaKind !== 'shows') await (refreshMedia ? refreshMedia(value, catalogOptions.value) : refresh(value, catalogOptions.value))
  else await refresh(query.value, catalogOptions.value)
}

async function scanSources() {
  if (scanBusy.value) return
  submittingScans.value = true
  error.value = null
  try {
    for (const source of sourceItems.value.filter(item => item.enabled)) {
      try {
        await queueScan(source.id, query.value)
      } catch (caught) {
        error.value = caught instanceof Error ? caught.message : 'Unable to scan library'
      }
    }
  } finally {
    submittingScans.value = false
  }
}

async function rescanEmptySource() {
  const sourceID = emptyScanJob.value?.sourceId
  if (!sourceID || scanBusy.value) return
  error.value = null
  try {
    await queueScan(sourceID, query.value)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to scan library'
  }
}

async function confirmEmptySource() {
  const jobID = emptyScanJob.value?.id
  if (!jobID || confirmingEmptyScan.value) return
  confirmingEmptyScan.value = true
  error.value = null
  try {
    await confirmEmptyScan(jobID)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to confirm empty source'
  } finally {
    confirmingEmptyScan.value = false
  }
}

async function copyPath(path: string) {
  try {
    await navigator.clipboard.writeText(path)
  } catch {
    window.prompt(props.labels.contextCopyPath || 'Copy relative path', path)
  }
}

async function removeMovieRecord(id: number) {
  scrapeGeneration++
  error.value = null
  try {
    await api.deleteMediaItem(props.csrfToken, id)
    reports.value = reports.value.filter(({ item }) => 'seasonCount' in item || item.id !== id)
    if (selectedMovieId.value === id) emit('closeSelection')
    await refreshMedia(query.value)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to remove movie from library'
  }
}

async function removeTvShowRecord(showId: number) {
  scrapeGeneration++
  error.value = null
  try {
    await api.deleteTVShow(props.csrfToken, showId)
    reports.value = reports.value.filter(({ item }) => !('seasonCount' in item) || item.id !== showId)
    if (selectedTvSelection.value?.showId === showId) emit('closeSelection')
    await refreshTVShows(query.value)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to remove TV show from library'
  }
}

async function removeTvEpisodeRecord(episodeId: number, showId: number) {
  scrapeGeneration++
  error.value = null
  try {
    await api.deleteMediaItem(props.csrfToken, episodeId)
    await refreshTVShows(query.value)
    const selected = selectedTvSelection.value
    if (selected?.showId !== showId) return
    if (!error.value && !tvShowItems.value.some(show => show.id === showId)) {
      emit('closeSelection')
    } else if (selected.kind === 'episode' && selected.episodeId === episodeId) {
      emit('selectTvSelection', { kind: 'show', showId })
    }
    catalogRevision.value += 1
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to remove episode from library'
  }
}

function scrapeBlocked(item: CatalogItem) {
  if (applyingCandidate.value) return true
  if ('seasonCount' in item) return selectedTvSelection.value?.showId === item.id && tvInspector.value?.scrapeBlocked
  return selectedMovieId.value === item.id && movieInspector.value?.scrapeBlocked
}

function openScraper(item: CatalogItem, initialCandidates?: Candidate[]) {
  if (scrapeBlocked(item)) return
  scrapeGeneration++
  contextScraper.value = { item, initialCandidates }
}

async function refreshWrittenItem(item: CatalogItem) {
  if ('seasonCount' in item) {
    await refreshTVShows(query.value)
    if (selectedTvSelection.value?.showId === item.id) catalogRevision.value++
  } else {
    await refreshMedia(query.value)
    if (selectedMovieId.value === item.id) catalogRevision.value++
  }
}

async function applyScrapedCandidate(item: CatalogItem, candidate: Candidate, autoMatched = false) {
  if (scrapeBlocked(item)) return
  scrapeGeneration++
  applyingCandidate.value = true
  const modal = contextScraper.value
  error.value = null
  try {
    const result = await nfoResult('seasonCount' in item
      ? api.selectTVShowCandidate(props.csrfToken, item.id, candidate.id, showNfoCount(item))
      : api.selectCandidate(props.csrfToken, item.id, candidate.id))
    const match = autoMatched ? props.labels.autoScrapeMatched + ' · ' : ''
    const year = candidate.year ? ` (${candidate.year})` : ''
    rememberWrite({ item, title: `${match}${candidate.title}${year} · ${item.relativePath}`, outcome: result })
    await refreshWrittenItem(item)
  } catch (caught) {
    if (caught instanceof RequestError && caught.code === 'nfo_scope_changed') await refreshTVShows(query.value)
    error.value = nfoMessage(caught, props.labels)
  } finally {
    applyingCandidate.value = false
    if (contextScraper.value === modal) contextScraper.value = null
  }
}

async function retryWrite(report: NfoReport, file: api.NfoResult) {
  if (!reports.value.includes(report) || scrapeBlocked(report.item)) return
  scrapeGeneration++
  applyingCandidate.value = true
  try {
    const outcome = await retryNfoFile(props.csrfToken, report.outcome, file)
    if (!outcome || disposed) return
    reports.value = reports.value.map(row => row === report ? { ...report, outcome } : row)
    await refreshWrittenItem(report.item)
  } finally {
    applyingCandidate.value = false
  }
}

async function retryIndex(report: NfoReport, file: api.NfoResult) {
  if (!reports.value.includes(report) || scrapeBlocked(report.item)) return
  applyingCandidate.value = true
  try {
    const outcome = await retryNfoIndex(report.outcome, file, props.csrfToken)
    if (!outcome || disposed) return
    reports.value = reports.value.map(row => row === report ? { ...report, outcome } : row)
    await refreshWrittenItem(report.item)
  } finally {
    applyingCandidate.value = false
  }
}

async function autoScrape(item: CatalogItem) {
  if (scrapeBlocked(item)) return
  const generation = ++scrapeGeneration
  error.value = null
  try {
    const title = item.title || item.titleHint
    const year = item.year ?? item.yearHint
    const searchCandidates = 'seasonCount' in item ? api.tvShowCandidates : api.candidates
    const res = await searchCandidates(item.id, title)
    if (generation !== scrapeGeneration) return
    const list = res.items || []
    if ('seasonCount' in item) {
      const latest = tvShowItems.value.find(show => show.id === item.id)
      if (!latest || showNfoCount(latest) !== showNfoCount(item)) {
        error.value = props.labels.nfo_scope_changed
        if (latest) openScraper(latest, list)
        return
      }
    }
    const match = pickConfidentCandidate(list, title, year)
    if (match) {
      await applyScrapedCandidate(item, match, true)
    } else {
      openScraper(item, list)
    }
  } catch (caught) {
    if (generation === scrapeGeneration) error.value = caught instanceof Error ? caught.message : 'Unable to search candidates'
  }
}

onMounted(async () => {
  await refresh(query.value, catalogOptions.value)
})
</script>

<template>
  <div class="workspace-shell">
    <TodoContextBar
      v-if="props.todoWorkItemId && props.todoScanId"
      :work-item-id="props.todoWorkItemId"
      :scan-id="props.todoScanId"
      :source-id="props.todoSourceId"
      :change-type="props.todoChangeType"
      :reason="props.todoReason"
      :csrf-token="csrfToken"
      :labels="labels"
    />
    <p v-if="error" class="workspace-alert" role="alert">{{ error }}</p>
    <div v-if="emptyScanJob" class="workspace-alert source-empty-alert" role="alert">
      <span>{{ labels.scanEmptyConfirmation || 'The source appears empty. Check that the media mount is connected before confirming removal.' }}</span>
      <span class="source-empty-actions">
        <button type="button" class="btn btn-outline btn-xs" :disabled="confirmingEmptyScan || scanBusy" @click="rescanEmptySource">{{ labels.rescanSource || 'Rescan after mounting' }}</button>
        <button type="button" class="btn btn-primary btn-xs" :disabled="confirmingEmptyScan || scanBusy" @click="confirmEmptySource">{{ confirmingEmptyScan ? (labels.saving || 'Saving…') : (labels.confirmEmptyScan || 'Confirm source is intentionally empty') }}</button>
      </span>
    </div>
    <div v-if="reports.length" class="write-reports">
      <NfoWriteStatus v-for="report in reports" :key="report.outcome.results?.[0]?.planId ?? report.title"
        :outcome="report.outcome" :title="report.title" :labels="labels" :disabled="!!scrapeBlocked(report.item)"
        @retry="retryWrite(report, $event)" @retry-index="retryIndex(report, $event)" @dismiss="dismiss(report)" />
    </div>
    <!-- Sources are still loading or failed to load: never show onboarding. -->
    <div v-if="!sourcesLoaded && !hasSources && !hasSelection" class="source-onboarding" role="status">
      <div v-if="sourcesError" class="onboarding-card source-load-state">
        <p>{{ labels.sourcesLoadFailed || 'Unable to load media sources.' }}</p>
        <button type="button" class="btn btn-ghost btn-sm" @click="refresh()">{{ labels.refresh || 'Refresh' }}</button>
      </div>
      <div v-else class="loading-inline">
        <div class="loading-spinner"></div>
        <span>{{ labels.loadingLibrary || 'Loading library…' }}</span>
      </div>
    </div>

    <!-- Confirmed zero sources -->
    <div v-else-if="!hasSources && !hasSelection" class="source-onboarding">
      <div class="onboarding-card">
        <svg class="onboard-icon" viewBox="0 0 24 24" fill="currentColor">
          <path d="M20 6h-8l-2-2H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2zm0 12H4V8h16v10z"/>
        </svg>
        <h2>{{ labels.firstSource || 'Add your first media folder' }}</h2>
        <p>{{ labels.openSettingsForSource || 'Go to Settings to configure mounted media directories.' }}</p>
      </div>
    </div>

    <!-- Main Workspace Split Pane -->
    <div v-else class="split-pane-layout" :class="{ 'mobile-show-detail': hasSelection, 'catalog-expanded': catalogExpanded }">
      <button v-if="hasSelection" type="button" class="catalog-toggle btn btn-ghost" :aria-expanded="catalogExpanded"
        aria-controls="library-catalog" @click="catalogExpanded = !catalogExpanded">{{ labels.catalogLabel }}</button>
      <!-- Movies Mode -->
      <template v-if="props.mediaKind !== 'shows'">
        <MediaCatalog id="library-catalog"
          :items="mediaItems"
          :initial-query="query"
          :initial-options="catalogOptions"
          :total="mediaTotal"
          :loading="mediaLoading"
          :load-error="mediaError"
          :has-more="mediaHasMore"
          @load-more="loadMoreMedia"
          :selected-id="selectedMovieId"
          :active-job="activeJob"
          :scanning="scanBusy"
          :queued-count="queuedCount"
          :active-job-count="activeJobCount"
          :labels="labels"
          @search="search"
          @select="emit('selectMovie', $event)"
          @open-tab="(id, tab) => emit('selectMovie', id, tab)"
          @scrape="openScraper"
          @auto-scrape="autoScrape"
          @delete="removeMovieRecord"
          @copy-path="copyPath"
          @scan="scanSources"
        />
        <MovieInspector
          ref="movieInspector"
          :key="selectedMovieId ?? 'no-selection'"
          :report-write="rememberWrite"
          @write-intent="cancelAutoScrape"
          :scan-revision="scanRevision + catalogRevision"
          :item-id="selectedMovieId"
          :active-tab="activeTab"
          :csrf-token="csrfToken"
          :labels="labels"
          @select-tab="emit('selectTab', $event)"
          @close="emit('closeSelection')"
          @metadata-saved="refresh(query)"
        />
      </template>

      <!-- TV Shows Mode -->
      <template v-else>
        <TVShowCatalog id="library-catalog"
          :items="tvShowItems"
          :initial-query="query"
          :initial-options="catalogOptions"
          :selected="selectedTvSelection"
          :active-job="activeJob"
          :scanning="scanBusy"
          :queued-count="queuedCount"
          :active-job-count="activeJobCount"
          :labels="labels"
          @search="search"
          @select="emit('selectTvSelection', $event)"
          @open-tab="(selection, tab) => emit('selectTvSelection', selection, tab)"
          @scrape-show="openScraper"
          @auto-scrape-show="autoScrape"
          @delete-show="removeTvShowRecord"
          @delete-episode="removeTvEpisodeRecord"
          @copy-path="copyPath"
          @scan="scanSources"
        />
        <TVShowInspector
          ref="tvInspector"
          @select-episode="emit('selectTvSelection', $event)"
          :report-write="rememberWrite"
          @write-intent="cancelAutoScrape"
          :scan-revision="scanRevision + catalogRevision"
          :selection="selectedTvSelection"
          @metadata-saved="refreshTVShows(query)"
          :active-tab="activeTab"
          :csrf-token="csrfToken"
          :labels="labels"
          @select-tab="emit('selectTab', $event)"
          @close="emit('closeSelection')"
        />
      </template>
    </div>

    <ScraperModal
      v-if="contextScraper && scraperItem"
      :key="scraperItem.id"
      :item-id="scraperItem.id"
      :item-title="scraperItem.title || scraperItem.titleHint"
      :item-year="scraperItem.year ?? scraperItem.yearHint"
      :disabled="!!scrapeBlocked(scraperItem)"
      :initial-candidates="contextScraper.initialCandidates"
      :show="'seasonCount' in scraperItem ? scraperItem : undefined"
      :labels="labels"
      @select="applyScrapedCandidate(scraperItem, $event)"
      @close="contextScraper = null"
    />
    <div v-if="draftGuard.dialogOpen.value" class="draft-guard-backdrop" role="presentation">
      <section class="draft-guard-dialog" role="dialog" aria-modal="true" :aria-labelledby="'draft-guard-title'">
        <h2 id="draft-guard-title">{{ labels.draftChangesTitle || 'Unsaved changes' }}</h2>
        <p>{{ labels.draftChangesPrompt || 'Continue editing, discard the draft, or save it to the library before leaving?' }}</p>
        <div class="draft-guard-actions">
          <button type="button" class="btn btn-outline" @click="draftGuard.choose('continue')">{{ labels.draftContinue || 'Continue editing' }}</button>
          <button type="button" class="btn btn-outline" @click="draftGuard.choose('discard')">{{ labels.draftDiscard || 'Discard' }}</button>
          <button type="button" class="btn btn-primary" :disabled="draftGuard.saving.value" @click="draftGuard.choose('save')">{{ draftGuard.saving.value ? (labels.saving || 'Saving…') : (labels.draftSaveLibrary || 'Save to library') }}</button>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.workspace-shell {
  width: 100%;
  height: 100%;
  overflow: hidden;
  background: var(--surface-base, #0c1324);
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.write-reports {
  flex: none;
  max-height: 30dvh;
  overflow: auto;
}

.workspace-alert {
  flex: none;
  margin: 0;
  padding: 8px 12px;
  max-height: 6rem;
  overflow: auto;
  overflow-wrap: anywhere;
  color: var(--error, #ffb4ab);
  background: var(--surface-container, #191f31);
}

.source-empty-alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--tertiary, #ffb95f);
}

.source-empty-actions,
.draft-guard-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.draft-guard-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1000;
  display: grid;
  place-items: center;
  padding: 20px;
  background: rgb(0 0 0 / 55%);
}

.draft-guard-dialog {
  width: min(420px, 100%);
  padding: 20px;
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-lg, 0.5rem);
  background: var(--surface-container, #191f31);
  color: var(--on-surface, #dce1fb);
  box-shadow: 0 16px 42px rgb(0 0 0 / 40%);
}

.draft-guard-dialog h2 { margin: 0 0 8px; font-size: 17px; }
.draft-guard-dialog p { margin: 0 0 18px; color: var(--on-surface-variant, #c7c4d7); line-height: 1.5; }

.split-pane-layout {
  display: flex;
  flex: 1;
  min-height: 0;
  min-width: 0;
  width: 100%;
  height: 100%;
  overflow: hidden;
}

.source-onboarding {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 2rem;
}

.onboarding-card {
  max-width: 480px;
  text-align: center;
  padding: 3rem 2rem;
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-xl, 0.75rem);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}

.onboard-icon {
  width: 48px;
  height: 48px;
  color: var(--tertiary, #ffb95f);
  opacity: 0.8;
}

.onboarding-card h2 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  color: var(--on-surface, #dce1fb);
}

.onboarding-card p {
  margin: 0;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 13px;
  line-height: 1.6;
}

.source-load-state {
  gap: 16px;
}

.loading-inline {
  display: flex;
  align-items: center;
  gap: 10px;
  color: var(--outline, #908fa0);
  font-size: 13px;
}

.loading-spinner {
  width: 20px;
  height: 20px;
  border: 2px solid var(--primary, #c0c1ff);
  border-top-color: transparent;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

/* ── Mobile Responsive Logic ──────────────────────────────── */
@media (max-width: 760px) {
  .split-pane-layout :deep(.catalog-panel) {
    width: 100%;
    min-width: 100%;
    border-right: none;
  }

  .split-pane-layout.mobile-show-detail :deep(.catalog-panel) {
    display: none;
  }

  .split-pane-layout:not(.mobile-show-detail) :deep(.inspector-workspace) {
    display: none;
  }
}
.catalog-toggle { display: none; }
@media (760px < width <= 1100px) {
  .mobile-show-detail {
    display: grid;
    grid-template-rows: auto minmax(0, 1fr);
    grid-template-columns: minmax(0, 1fr);
  }
  .mobile-show-detail.catalog-expanded { grid-template-columns: 320px minmax(0, 1fr); }
  .catalog-toggle {
    display: block;
    grid-column: 1 / -1;
    text-align: start;
    height: 36px;
    padding-inline: 14px;
  }
  .mobile-show-detail:not(.catalog-expanded) > :deep(.catalog-panel) { display: none; }
}
</style>
