<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'
import ScraperModal from './ScraperModal.vue'
import { useNfoRaw } from '@/composables/useNfoRaw'
import { nfoMessage, nfoResult, useNfoWrite, type ReportWrite } from '@/composables/useNfoWrite'
import NfoWriteStatus from './NfoWriteStatus.vue'
import NfoPreview from './NfoPreview.vue'
import MobileEditActions from './inspector/MobileEditActions.vue'
import InspectorToolbar from './inspector/InspectorToolbar.vue'
import type { InspectorTab } from '@/router'
import MovieInspectorHero from './inspector/MovieInspectorHero.vue'
import MovieOverviewTab, { type MovieDraft } from './inspector/MovieOverviewTab.vue'
import MovieArtworkTab from './inspector/MovieArtworkTab.vue'
import MovieCastTab, { type CastMember } from './inspector/MovieCastTab.vue'
import MovieNfoTab from './inspector/MovieNfoTab.vue'
import MovieFileAuditTab from './inspector/MovieFileAuditTab.vue'
import VersionComparePanel from './VersionComparePanel.vue'
import { useInspectorScanRefresh } from '@/composables/useInspectorScanRefresh'
import { useMediaInspection } from '@/composables/useMediaInspection'

const props = defineProps<{
  itemId: number | null
  scanRevision?: number
  reportWrite?: ReportWrite
  activeTab?: InspectorTab
  csrfToken: string
  labels: Record<string, string>
}>()

const emit = defineEmits<{
  close: []
  selectTab: [tab: InspectorTab]
  metadataSaved: []
  writeIntent: []
}>()

const detail = shallowRef<{
  item: api.MediaItem
  metadata: api.Metadata
  metadataOrigin: 'draft' | 'nfo' | 'empty' | 'indexed'
  metadataWarning?: string
  writable: boolean
  writeBlocked?: boolean
} | null>(null)

const localActiveTab = shallowRef<InspectorTab>('overview')
const activeTab = computed(() => props.activeTab ?? localActiveTab.value)
const showScraperModal = shallowRef(false)
const { raw, unreadable, reload: loadNfoRaw } = useNfoRaw(
  () => activeTab.value === 'nfo' ? props.itemId : null,
  () => api.movieNfoRaw(props.itemId!),
)
const { outcome, report, retryFile, retryIndex } = useNfoWrite(() => props.csrfToken, props.reportWrite)
const previewOpener = shallowRef<HTMLElement | null>(null)
const writePlan = shallowRef<api.WritePlan | null>(null)
const isEditing = shallowRef(false)
// Serialize mutations across selections; only the pending operation releases this flag.
const isSaving = shallowRef(false)
const isLoading = shallowRef(false)
const error = shallowRef<string | null>(null)
const availability = shallowRef<'ready' | 'checking' | 'missing' | 'uncertain'>('ready')
const mutationsBlocked = computed(() => availability.value !== 'ready')
defineExpose({
  scrapeBlocked: computed(() => mutationsBlocked.value || isSaving.value || isLoading.value || !!writePlan.value || !detail.value?.writable),
  isDraftDirty: () => draftIsDirty.value,
  saveDraftToLibrary,
  discardDraft: cancelEditing,
})
let selectionGeneration = 0
let disposed = false
onBeforeUnmount(() => { disposed = true; selectionGeneration++ })
let detailRequestSequence = 0
let detailController: AbortController | undefined
onBeforeUnmount(() => { detailRequestSequence++; detailController?.abort() })
const {
  inspection,
  isLoading: isInspectionLoading,
  error: inspectionError,
} = useMediaInspection(() => props.itemId)

const draft = reactive<MovieDraft>({
  title: '',
  originalTitle: '',
  year: null,
  overview: '',
  runtimeMinutes: null,
  genres: [],
  posterUrl: '',
  backdropUrl: '',
  director: '',
  writers: '',
  studio: '',
  rating: null,
  votes: null,
  contentRating: '',
  cast: [],
  lockedFields: [],
})

const scraperLabels = computed(() => ({
  ...props.labels,
  matchingItems: props.labels.movieCandidateDisclosure || 'matches. Selection uses saved locks, discards unsaved edits/locks, and immediately writes NFO. Save first to protect changes.',
}))

function toggleFieldLock(field: string) {
  if (!isEditing.value || isSaving.value) return
  draft.lockedFields = draft.lockedFields.includes(field)
    ? draft.lockedFields.filter(value => value !== field)
    : [...draft.lockedFields, field]
}

const cleanDraft = shallowRef('')
const draftIsDirty = computed(() => JSON.stringify(draft) !== cleanDraft.value)

const castList = computed<CastMember[]>(() =>
  [
    ...splitValues(draft.director).map((name, index) => ({ id: `director-${index}`, name, role: props.labels.director || 'Director' })),
    ...splitValues(draft.writers).map((name, index) => ({ id: `writer-${index}`, name, role: props.labels.writer || 'Writer' })),
    ...draft.cast.map((person, index) => ({ id: `cast-${index}-${person.name}`, name: person.name, role: person.role, avatar: person.profileUrl })),
  ]
)

const resolvedBackdrop = computed(() => {
  if (!detail.value) return ''
  const localBackdrop = detail.value.item.sidecars.find(s => {
    const filename = s.relativePath.split('/').pop()?.toLowerCase() || ''
    return ['fanart', 'backdrop', 'background'].some(k => filename === k || filename.startsWith(k + '.'))
  })
  if (localBackdrop) {
    return api.mediaArtworkUrl(detail.value.item.id, localBackdrop.relativePath)
  }
  return ''
})

function applyMetadataToDraft(meta: Partial<api.Metadata>, fallbackTitle = '', fallbackYear: number | null = null) {
  draft.title = meta.title || fallbackTitle
  draft.originalTitle = meta.originalTitle ?? fallbackTitle
  draft.year = meta.year ?? (meta.title || meta.lockedFields?.includes('year') ? null : fallbackYear)
  draft.overview = meta.overview || ''
  draft.runtimeMinutes = meta.runtimeMinutes ?? null
  draft.genres = [...(meta.genres || [])]
  draft.posterUrl = meta.posterUrl || ''
  draft.backdropUrl = meta.backdropUrl || ''
  draft.rating = meta.rating ?? null
  draft.votes = meta.votes ?? null
  draft.contentRating = meta.contentRating || ''
  draft.director = (meta.directors || []).join(', ')
  draft.writers = (meta.writers || []).join(', ')
  draft.studio = (meta.studios || []).join(', ')
  draft.cast = [...(meta.cast || [])]
  draft.lockedFields = [...(meta.lockedFields || [])]
  cleanDraft.value = JSON.stringify(draft)
}

function splitValues(value: string): string[] {
  return value.split(',').map(part => part.trim()).filter(Boolean)
}

function buildMetadataPayload(): api.Metadata {
  return {
    mediaItemId: props.itemId ?? 0,
    provider: detail.value?.metadata.provider || 'tmdb',
    providerId: detail.value?.metadata.providerId || '',
    title: draft.title,
    originalTitle: draft.originalTitle,
    year: draft.year,
    overview: draft.overview,
    runtimeMinutes: draft.runtimeMinutes,
    genres: [...draft.genres],
    posterUrl: draft.posterUrl,
    backdropUrl: draft.backdropUrl,
    rating: draft.rating,
    votes: draft.votes,
    contentRating: draft.contentRating,
    directors: splitValues(draft.director),
    writers: splitValues(draft.writers),
    studios: splitValues(draft.studio),
    cast: [...draft.cast],
    lockedFields: [...draft.lockedFields],
  }
}

async function loadDetail(id: number) {
  const requestSequence = ++detailRequestSequence
  detailController?.abort()
  const controller = new AbortController()
  detailController = controller
  isLoading.value = true
  error.value = null
  try {
    const result = await api.mediaDetail(id, controller.signal)
    if (requestSequence !== detailRequestSequence || props.itemId !== id) return
    detail.value = result
    availability.value = 'ready'
    applyMetadataToDraft(result.metadata, result.item.titleHint, result.item.yearHint)
    if (!result.metadata.title && !draft.lockedFields.includes('posterUrl') && result.item.posterUrl) draft.posterUrl = result.item.posterUrl
    cleanDraft.value = JSON.stringify(draft)
  } catch (caught) {
    if (requestSequence !== detailRequestSequence || props.itemId !== id || controller.signal.aborted) return
    availability.value = caught instanceof RequestError && caught.status === 404 ? 'missing' : 'uncertain'
    error.value = caught instanceof Error ? caught.message : props.labels.errorLoadMedia
  } finally {
    if (requestSequence === detailRequestSequence) isLoading.value = false
  }
}

watch(() => props.itemId, id => {
  selectionGeneration++
  availability.value = 'ready'
  // Drop all selection-owned state before requesting another movie.
  detail.value = null
  applyMetadataToDraft({})
  error.value = null
  showScraperModal.value = false
  outcome.value = null
  writePlan.value = null
  isEditing.value = false
  if (id) {
    if (props.activeTab === undefined) localActiveTab.value = 'overview'
    loadDetail(id)
  } else {
    detailRequestSequence += 1
    detailController?.abort()
    isLoading.value = false
  }
}, { immediate: true })

const { retry: retryScanRefresh, waitForCheck } = useInspectorScanRefresh(
  () => props.scanRevision,
  // Artwork/file workshops own preview and mutation state: defer until leaving them.
  () => isEditing.value || draftIsDirty.value || isSaving.value || isLoading.value ||
    showScraperModal.value || !!writePlan.value || activeTab.value === 'artwork' || activeTab.value === 'files',
  async (canApply, signal, isCurrent) => {
    const id = props.itemId
    if (!id) return
    const sequence = detailRequestSequence
    availability.value = 'checking'
    try {
      const result = await api.mediaDetail(id, signal)
      if (!isCurrent() || signal.aborted || sequence !== detailRequestSequence || props.itemId !== id) return
      availability.value = 'ready'
      if (!canApply()) {
        if (detail.value) detail.value = { ...detail.value, writable: result.writable, writeBlocked: result.writeBlocked }
        return
      }
      void loadNfoRaw()
      detail.value = result
      error.value = null
      applyMetadataToDraft(result.metadata, result.item.titleHint, result.item.yearHint)
      if (!result.metadata.title && !draft.lockedFields.includes('posterUrl') && result.item.posterUrl) draft.posterUrl = result.item.posterUrl
      cleanDraft.value = JSON.stringify(draft)
    } catch (caught) {
      if (!isCurrent() || sequence !== detailRequestSequence || props.itemId !== id) return
      availability.value = caught instanceof RequestError && caught.status === 404 ? 'missing' : 'uncertain'
      if (!canApply() || availability.value !== 'missing') return
      detail.value = null
      applyMetadataToDraft({})
      error.value = caught instanceof Error ? caught.message : 'Unable to refresh details'
    }
  },
)

function selectTab(tab: InspectorTab) {
  localActiveTab.value = tab
  emit('selectTab', tab)
}

function cancelEditing() {
  if (isSaving.value || writePlan.value) return
  error.value = null
  if (detail.value) {
    applyMetadataToDraft(detail.value.metadata, detail.value.item.titleHint, detail.value.item.yearHint)
  }
  isEditing.value = false
}

async function saveDraftToLibrary(): Promise<boolean> {
  const id = props.itemId
  if (!id || !detail.value || isSaving.value || !draftIsDirty.value || mutationsBlocked.value) return false
  const generation = selectionGeneration
  isSaving.value = true
  error.value = null
  try {
    await api.saveMetadata(props.csrfToken, id, buildMetadataPayload())
    if (generation !== selectionGeneration || props.itemId !== id) return false
    cleanDraft.value = JSON.stringify(draft)
    isEditing.value = false
    emit('metadataSaved')
    return true
  } catch (caught) {
    if (generation === selectionGeneration) error.value = caught instanceof Error ? caught.message : props.labels.errorSaveMetadata
    return false
  } finally {
    if (generation === selectionGeneration) isSaving.value = false
  }
}

async function triggerNfoPreview() {
  const id = props.itemId
  if (!id || !canWrite.value || isSaving.value || writePlan.value) return
  const generation = selectionGeneration
  emit('writeIntent')
  previewOpener.value = document.activeElement instanceof HTMLElement ? document.activeElement : null
  isSaving.value = true
  error.value = null
  try {
    const plan = await api.previewNfo(props.csrfToken, id, buildMetadataPayload())
    if (generation !== selectionGeneration || !await waitForCheck() || generation !== selectionGeneration || !canWrite.value) return
    if (plan.mediaItemId !== id || !plan.id) throw new Error(props.labels.tvPlanMismatch)
    writePlan.value = plan
  } catch (caught) {
    if (generation === selectionGeneration) error.value = nfoMessage(caught, props.labels)
  } finally {
    isSaving.value = false
  }
}

async function writeMovie(candidate?: api.Candidate) {
  const id = props.itemId
  const plan = writePlan.value
  if (!id || !detail.value || !canWrite.value || isSaving.value) return
  if (candidate ? !!plan : !plan || plan.conflict || plan.mediaItemId !== id) return
  emit('writeIntent')
  const generation = selectionGeneration
  const item = detail.value.item
  const target = { item, title: [candidate?.title, item.relativePath].filter(Boolean).join(' · ') }
  isSaving.value = true
  error.value = null
  outcome.value = null
  try {
    const result = await nfoResult(candidate
      ? api.selectCandidate(props.csrfToken, id, candidate.id)
      : api.applyNfo(props.csrfToken, plan!.id))
    report(target, result, generation === selectionGeneration)
    if (generation !== selectionGeneration) return
    emit('metadataSaved')
    isEditing.value = false
    await loadDetail(id)
  } catch (caught) {
    if (generation === selectionGeneration) error.value = nfoMessage(caught, props.labels)
  } finally {
    if (generation === selectionGeneration) {
      showScraperModal.value = false
      writePlan.value = null
      void loadNfoRaw()
    }
    isSaving.value = false
  }
}

async function retryWrite(item: api.NfoResult) {
  if (!canWrite.value || isSaving.value || writePlan.value) return
  isSaving.value = true
  try {
    if (await retryFile(item) && !disposed) {
      void loadNfoRaw()
      emit('metadataSaved')
    }
  } finally {
    isSaving.value = false
  }
}

async function retryCatalogIndex(item: api.NfoResult) {
  if (!canWrite.value || isSaving.value || writePlan.value) return
  isSaving.value = true
  try {
    if (await retryIndex(item) && !disposed) {
      void loadNfoRaw()
      emit('metadataSaved')
    }
  } finally {
    isSaving.value = false
  }
}

const headerVisible = computed(() => Boolean(detail.value && !isLoading.value))
const canWrite = computed(() => Boolean(detail.value?.writable && !mutationsBlocked.value))

function openScraper() {
  if (!canWrite.value || isSaving.value || writePlan.value) return
  emit('writeIntent')
  showScraperModal.value = true
}
</script>

<template>
  <main class="inspector-workspace" :aria-label="labels.details">
    <template v-if="!headerVisible">
      <button v-if="itemId" class="inspector-back btn btn-outline" type="button" @click="emit('close')">‹ {{ labels.backToList }}</button>
      <InspectorToolbar :active-tab="activeTab" :has-detail="false" :labels="labels" @select-tab="selectTab" />
    </template>

    <!-- Error Alert -->
    <div v-if="mutationsBlocked" class="read-only-banner" role="alert">
      {{ availability === 'missing' ? (labels.scanTargetMissing || 'This selection is no longer in the library. Your unsaved input is retained; writes are disabled.') : (labels.scanTargetUncertain || 'Checking selection availability. Unsaved input is retained; writes are disabled until verified.') }}
      <button v-if="availability !== 'checking'" class="btn btn-outline" type="button" @click="retryScanRefresh">{{ labels.retry || 'Retry' }}</button>
    </div>

    <NfoWriteStatus v-if="outcome" :outcome="outcome" :labels="labels"
      :disabled="!canWrite || isSaving || !!writePlan" @retry="retryWrite" @retry-index="retryCatalogIndex" @dismiss="outcome = null" />

    <div v-if="error" class="inspector-error" role="alert">
      {{ error }}
    </div>

    <div v-if="detail?.metadataWarning === 'invalid_nfo'" class="read-only-banner" role="status">
      {{ labels.invalidNfoFallback }}
    </div>
    <div v-if="detail?.metadataWarning === 'source_unavailable'" class="read-only-banner" role="status">
      {{ labels.sourceUnavailableFallback || 'The media source is unavailable. Showing indexed information; filesystem writes are paused.' }}
    </div>

    <!-- Read-Only Banner -->
    <div v-if="detail && !detail.writable" class="read-only-banner">
      {{ labels.readOnly }}
    </div>

    <!-- Empty State -->
    <div v-if="!itemId" class="no-selection-state">
      <svg class="no-sel-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
        <rect x="2" y="4" width="20" height="16" rx="2" />
        <path d="M8 4v16M16 4v16M2 12h20" />
      </svg>
      <p>{{ labels.noMatch }}</p>
    </div>

    <!-- Loading State -->
    <div v-else-if="isLoading" class="loading-state">
      <div class="loading-spinner"></div>
      <p>{{ labels.loading }}</p>
    </div>

    <!-- Tab Panels Container -->
    <div v-else-if="detail" class="inspector-content">
      <MovieInspectorHero
        :inert="!!writePlan"
        :draft="draft"
        :item="detail.item"
        :backdrop-url="resolvedBackdrop || draft.backdropUrl"
        :is-editing="isEditing"
        :is-writable="detail.writable"
        :is-saving="isSaving"
        :mutations-blocked="mutationsBlocked"
        :locks-disabled="!isEditing || isSaving"
        :labels="labels"
        @toggle-lock="toggleFieldLock"
        @toggle-edit="isEditing = true"
        @cancel-edit="cancelEditing"
        @save-edit="triggerNfoPreview"
        @scrape="openScraper"
        @close="emit('close')"
        :inspection="inspection"
        :inspection-loading="isInspectionLoading"
        :primary-action="activeTab === 'overview' || activeTab === 'cast'"
      />
      <InspectorToolbar :active-tab="activeTab" has-detail :labels="labels" @select-tab="selectTab" />
      <div class="inspector-tab-body" :class="{ 'inspector-tab-body--tool': activeTab !== 'overview' }">
        <MovieOverviewTab
          v-if="activeTab === 'overview'"
          :draft="draft"
          :inert="isSaving || !!writePlan"
          :cast="castList"
          :item="detail.item"
          :is-editing="isEditing"
          :locks-disabled="!isEditing || isSaving"
          :labels="labels"
          @toggle-lock="toggleFieldLock"
          :inspection="inspection"
        />

        <VersionComparePanel
          v-if="activeTab === 'overview' && detail.metadata.providerId"
          :media-id="detail.item.id"
          :provider-id="detail.metadata.providerId"
          :scan-revision="scanRevision"
          :csrf-token="csrfToken"
          :labels="labels"
        />

        <MovieArtworkTab
          :inert="mutationsBlocked"
          v-else-if="activeTab === 'artwork'"
          :item-id="detail.item.id"
          :sidecars="detail.item.sidecars"
          :poster-url="draft.posterUrl"
          :backdrop-url="draft.backdropUrl"
          :csrf-token="props.csrfToken"
          :writable="detail.writable && !mutationsBlocked"
          :labels="labels"
          @applied="loadDetail(detail.item.id)"
        />

        <MovieCastTab
          v-else-if="activeTab === 'cast'"
          :cast="castList"
          :labels="labels"
        />

        <MovieNfoTab
          :inert="mutationsBlocked"
          v-else-if="activeTab === 'nfo'"
          :raw="raw"
          :unreadable="unreadable"
          :read-only="!detail.writable"
          :disabled="!canWrite || isSaving"
          :labels="labels"
          @save-to-nfo="triggerNfoPreview"
        />

        <MovieFileAuditTab
          :inert="mutationsBlocked"
          v-else-if="activeTab === 'files'"
          :item="detail.item"
          :labels="labels"
          :inspection="inspection"
          :inspection-loading="isInspectionLoading"
          :inspection-error="inspectionError"
          :csrf-token="csrfToken"
          :disabled="mutationsBlocked || isSaving"
          :read-only="!detail.writable || detail.writeBlocked === true"
          :scan-revision="scanRevision"
        />
      </div>
    </div>

    <MobileEditActions v-if="headerVisible && isEditing"
      :save-label="isSaving ? labels.saving : labels.previewTvNfo"
      :cancel-label="labels.cancel" :writable="canWrite" :saving="isSaving"
      @save="triggerNfoPreview" @cancel="cancelEditing"
    />

    <!-- ── Scraper Modal (Modal Search & Direct Apply like MediaElch) ── -->
    <ScraperModal
      v-if="showScraperModal && itemId && detail"
      :item-id="itemId"
      :item-title="draft.title || detail.item.titleHint"
      :item-year="draft.year || detail.item.yearHint"
      :labels="scraperLabels"
      :disabled="!canWrite || isSaving"
      @select="writeMovie"
      @close="showScraperModal = false"
    />

    <!-- NFO Preview Modal -->
    <NfoPreview
      v-if="writePlan"
      :return-focus="previewOpener"
      :plan="writePlan"
      :applying="isSaving"
      :disabled="!canWrite"
      :labels="labels"
      @apply="writeMovie()"
      @close="!isSaving && (writePlan = null)"
    />
  </main>
</template>

<style scoped>
.inspector-workspace {
  flex: 1;
  height: 100%;
  background: var(--surface-base, #0c1324);
  display: flex;
  flex-direction: column;
  min-width: 0;
  max-width: 100%;
  overflow-x: hidden;
  box-sizing: border-box;
}

.inspector-error {
  padding: 8px 12px;
  background: var(--error-container, #93000a);
  color: var(--on-error-container, #ffdad6);
  font-size: 12px;
}

.read-only-banner {
  padding: 6px 12px;
  background: var(--tertiary-container, #ca8100);
  color: var(--on-tertiary-container, #3e2400);
  font-size: 12px;
  font-weight: 600;
}

.no-selection-state,
.loading-state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  color: var(--outline, #908fa0);
  font-size: 13px;
}

.no-sel-icon {
  width: 48px;
  height: 48px;
  opacity: 0.3;
}

.loading-spinner {
  width: 24px;
  height: 24px;
  border: 2px solid var(--primary, #c0c1ff);
  border-top-color: transparent;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.inspector-content {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 0;
  position: relative;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  container: inspector / inline-size;
}

</style>
