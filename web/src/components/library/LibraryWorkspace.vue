<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, shallowRef, watch } from 'vue'
import { useLibrary } from '@/composables/useLibrary'
import MediaCatalog from './MediaCatalog.vue'
import MovieInspector from './MovieInspector.vue'
import TVShowCatalog from './TVShowCatalog.vue'
import TVShowInspector from './TVShowInspector.vue'
import ScraperModal from './ScraperModal.vue'
import { pickConfidentCandidate } from '@/composables/autoScrapeMatch'
import * as api from '@/api/library'
import type { Candidate, MediaItem, TVSelection, TVShow, CatalogOptions } from '@/api/library'
import type { InspectorTab } from '@/router'

const props = defineProps<{
  csrfToken: string
  username: string
  labels: Record<string, string>
  mediaKind?: 'movies' | 'shows'
  selectedMovieId?: number | null
  selectedTvSelection?: TVSelection | null
  activeTab?: InspectorTab
}>()

const emit = defineEmits<{
  toggleLocale: []
  selectMovie: [id: number, tab?: InspectorTab]
  selectTvSelection: [selection: TVSelection, tab?: InspectorTab]
  selectTab: [tab: InspectorTab]
  closeSelection: []
}>()

const catalogExpanded = shallowRef(false)
const query = shallowRef('')
const submittingScans = shallowRef(false)
const statusNotice = shallowRef<string | null>(null)
const catalogRevision = shallowRef(0)
const contextScraper = shallowRef<{
  mediaType: 'movie' | 'tv'
  itemId: number
  itemTitle: string
  itemYear?: number | null
  initialCandidates?: Candidate[]
} | null>(null)
const applyingCandidate = shallowRef(false)
let scrapeGeneration = 0
onBeforeUnmount(() => { scrapeGeneration++ })
const movieInspector = shallowRef<InstanceType<typeof MovieInspector> | null>(null)
const tvInspector = shallowRef<InstanceType<typeof TVShowInspector> | null>(null)
const selectedMovieId = computed(() => props.selectedMovieId ?? null)
const selectedTvSelection = computed(() => props.selectedTvSelection ?? null)
const activeTab = computed(() => props.activeTab ?? 'overview')
const hasSelection = computed(() => props.mediaKind === 'shows' ? selectedTvSelection.value !== null : selectedMovieId.value !== null)

watch([selectedMovieId, selectedTvSelection], () => { catalogExpanded.value = false })

const { scanning, scanRevision, sourceItems, mediaItems, mediaTotal, mediaLoading, mediaError, mediaHasMore, loadMoreMedia, refreshMedia, refreshTVShows, tvShowItems, jobItems, error, sourcesLoaded, sourcesError, hasSources, refresh, scan: queueScan } = useLibrary(() => props.csrfToken)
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

async function search(value = '', options?: CatalogOptions) {
  query.value = value
  if (props.mediaKind !== 'shows') await refreshMedia(value, options)
  else await refresh(query.value)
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

async function copyPath(path: string) {
  try {
    await navigator.clipboard.writeText(path)
  } catch {
    window.prompt(props.labels.contextCopyPath || 'Copy relative path', path)
  }
}

async function removeMovieRecord(id: number) {
  scrapeGeneration++
  statusNotice.value = null
  error.value = null
  try {
    await api.deleteMediaItem(props.csrfToken, id)
    if (selectedMovieId.value === id) emit('closeSelection')
    await refreshMedia(query.value)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to remove movie from library'
  }
}

async function removeTvShowRecord(showId: number) {
  scrapeGeneration++
  statusNotice.value = null
  error.value = null
  try {
    await api.deleteTVShow(props.csrfToken, showId)
    if (selectedTvSelection.value?.showId === showId) emit('closeSelection')
    await refreshTVShows(query.value)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to remove TV show from library'
  }
}

async function removeTvEpisodeRecord(episodeId: number, showId: number) {
  scrapeGeneration++
  statusNotice.value = null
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

type ScrapeType = 'movie' | 'tv'

function scrapeBlocked(mediaType: ScrapeType, id: number) {
  if (applyingCandidate.value) return true
  if (mediaType === 'movie') return selectedMovieId.value === id && movieInspector.value?.scrapeBlocked
  return selectedTvSelection.value?.showId === id && tvInspector.value?.scrapeBlocked
}

function openScraper(mediaType: ScrapeType, item: MediaItem | TVShow, initialCandidates?: Candidate[]) {
  if (scrapeBlocked(mediaType, item.id)) return
  scrapeGeneration++
  contextScraper.value = {
    mediaType,
    itemId: item.id,
    itemTitle: item.title || item.titleHint,
    itemYear: item.year ?? item.yearHint,
    initialCandidates,
  }
}

async function applyScrapedCandidate(mediaType: ScrapeType, itemId: number, candidate: Candidate, autoMatched = false) {
  if (scrapeBlocked(mediaType, itemId)) return
  applyingCandidate.value = true
  const modal = contextScraper.value
  error.value = null
  statusNotice.value = null
  try {
    if (mediaType === 'tv') {
      await api.selectTVShowCandidate(props.csrfToken, itemId, candidate.id)
      await refreshTVShows(query.value)
      if (selectedTvSelection.value?.showId === itemId) catalogRevision.value += 1
    } else {
      await api.selectCandidate(props.csrfToken, itemId, candidate.id)
      await refreshMedia(query.value)
      if (selectedMovieId.value === itemId) catalogRevision.value += 1
    }
    if (autoMatched) {
      const yearLabel = candidate.year ? ` (${candidate.year})` : ''
      statusNotice.value = `${props.labels.autoScrapeMatched || 'Auto-matched'}: ${candidate.title}${yearLabel}`
    }
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to scrape item'
  } finally {
    applyingCandidate.value = false
    if (contextScraper.value === modal) contextScraper.value = null
  }
}

async function autoScrape(mediaType: ScrapeType, item: MediaItem | TVShow) {
  if (scrapeBlocked(mediaType, item.id)) return
  const generation = ++scrapeGeneration
  error.value = null
  statusNotice.value = null
  try {
    const title = item.title || item.titleHint
    const year = item.year ?? item.yearHint
    const searchCandidates = mediaType === 'movie' ? api.candidates : api.tvShowCandidates
    const res = await searchCandidates(item.id, title)
    if (generation !== scrapeGeneration) return
    const list = res.items || []
    const match = pickConfidentCandidate(list, title, year)
    if (match) {
      await applyScrapedCandidate(mediaType, item.id, match, true)
    } else {
      openScraper(mediaType, item, list)
    }
  } catch (caught) {
    if (generation === scrapeGeneration) error.value = caught instanceof Error ? caught.message : 'Unable to search candidates'
  }
}

onMounted(async () => {
  await refresh()
})
</script>

<template>
  <div class="workspace-shell">
    <p v-if="error" class="workspace-alert" role="alert">{{ error }}</p>
    <p v-else-if="statusNotice" class="workspace-notice" role="status">{{ statusNotice }}</p>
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
          @scrape="openScraper('movie', $event)"
          @auto-scrape="autoScrape('movie', $event)"
          @delete="removeMovieRecord"
          @copy-path="copyPath"
          @scan="scanSources"
        />
        <MovieInspector
          ref="movieInspector"
          :key="selectedMovieId ?? 'no-selection'"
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
          :selected="selectedTvSelection"
          :active-job="activeJob"
          :scanning="scanBusy"
          :queued-count="queuedCount"
          :active-job-count="activeJobCount"
          :labels="labels"
          @search="search"
          @select="emit('selectTvSelection', $event)"
          @open-tab="(selection, tab) => emit('selectTvSelection', selection, tab)"
          @scrape-show="openScraper('tv', $event)"
          @auto-scrape-show="autoScrape('tv', $event)"
          @delete-show="removeTvShowRecord"
          @delete-episode="removeTvEpisodeRecord"
          @copy-path="copyPath"
          @scan="scanSources"
        />
        <TVShowInspector
          ref="tvInspector"
          @select-episode="emit('selectTvSelection', $event)"
          :key="selectedTvSelection?.showId ?? 'no-selection'"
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
      v-if="contextScraper"
      :key="`${contextScraper.mediaType}-${contextScraper.itemId}`"
      :item-id="contextScraper.itemId"
      :item-title="contextScraper.itemTitle"
      :item-year="contextScraper.itemYear"
      :disabled="!!scrapeBlocked(contextScraper.mediaType, contextScraper.itemId)"
      :initial-candidates="contextScraper.initialCandidates"
      :media-type="contextScraper.mediaType"
      :labels="labels"
      @select="applyScrapedCandidate(contextScraper.mediaType, contextScraper.itemId, $event)"
      @close="contextScraper = null"
    />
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

.workspace-notice {
  flex: none;
  margin: 0;
  padding: 8px 12px;
  font-size: 12px;
  color: var(--secondary, #4edea3);
  background: var(--surface-container, #191f31);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
}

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
