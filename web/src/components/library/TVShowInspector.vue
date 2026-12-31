<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'
import { tvScopeKey, useTVEditDraft } from '@/composables/useTVEditDraft'
import { showNfoCount } from '@/composables/autoScrapeMatch'
import { useNfoRaw } from '@/composables/useNfoRaw'
import { nfoMessage, nfoResult, useNfoWrite, type ReportWrite } from '@/composables/useNfoWrite'
import NfoWriteStatus from './NfoWriteStatus.vue'
import NfoPreview from './NfoPreview.vue'
import MobileEditActions from './inspector/MobileEditActions.vue'
import InspectorToolbar from './inspector/InspectorToolbar.vue'
import type { InspectorTab } from '@/router'
import TVSeasonJobPanel from './inspector/TVSeasonJobPanel.vue'
import TVCandidateComparison from './inspector/TVCandidateComparison.vue'
import TVBatchPanel from './inspector/TVBatchPanel.vue'
import { useTVSeasonJob } from '@/composables/useTVSeasonJob'
import { requestTVShowDetail } from '@/composables/tvShowDetailRequest'
import { logoArtworkKind } from './inspector/logoArtwork'
import HeroAssetStatus from './inspector/HeroAssetStatus.vue'
import TVInspectorHero from './inspector/TVInspectorHero.vue'
import TVOverviewTab from './inspector/TVOverviewTab.vue'
import TVArtworkTab from './inspector/TVArtworkTab.vue'
import TVFileAuditTab from './inspector/TVFileAuditTab.vue'
import MovieCastTab, { type CastMember as DisplayCastMember } from './inspector/MovieCastTab.vue'
import MovieNfoTab from './inspector/MovieNfoTab.vue'
import ScraperModal from './ScraperModal.vue'
import { useInspectorScanRefresh } from '@/composables/useInspectorScanRefresh'
import { useMediaInspection } from '@/composables/useMediaInspection'

const props = defineProps<{
  selection: api.TVSelection | null
  scanRevision?: number
  reportWrite?: ReportWrite
  activeTab?: InspectorTab
  csrfToken: string
  labels: Record<string, string>
}>()

const emit = defineEmits<{
  close: []
  selectTab: [tab: InspectorTab]
  selectEpisode: [selection: api.TVSelection]
  metadataSaved: []
  writeIntent: []
}>()

const detail = shallowRef<api.TVShowDetail | null>(null)
const localActiveTab = shallowRef<InspectorTab>('overview')
const activeTab = computed(() => props.activeTab ?? localActiveTab.value)
const seasonPanelOpen = shallowRef(false)
const showScraperModal = shallowRef(false)
const showCandidateComparison = shallowRef(false)
const showBatchPanel = shallowRef(false)
const candidateComparison = shallowRef<api.TVCandidateComparison | null>(null)
const selectedEpisodeId = shallowRef<number | null>(null)
const isEditing = shallowRef(false)
const isSaving = shallowRef(false)
const writePlan = shallowRef<api.WritePlan | null>(null)
const previewOpener = shallowRef<HTMLElement | null>(null)
const savedMessage = shallowRef('')
const isLoading = shallowRef(false)
const error = shallowRef<string | null>(null)
const isLocked = shallowRef(false)
const availability = shallowRef<'ready' | 'checking' | 'missing' | 'uncertain'>('ready')
const mutationsBlocked = computed(() => availability.value !== 'ready' || seasonJob.busy.value ||
  (props.selection?.kind === 'season' && (!seasonJob.verified.value || seasonJob.hasActive.value)))
defineExpose({
  scrapeBlocked: computed(() => mutationsBlocked.value || isSaving.value || isLoading.value || !!writePlan.value || !detail.value?.writable),
  isDraftSavePending: () => isSaving.value,
})
let selectionGeneration = 0
let initializingScope = false
let mutationSequence = 0
let disposed = false
onBeforeUnmount(() => { disposed = true; selectionGeneration++ })
let detailRequestSequence = 0
const { outcome, report, retryFile } = useNfoWrite(() => props.csrfToken, props.reportWrite)

const showId = computed(() => props.selection?.showId ?? null)
const inspectionEpisodeId = computed(() =>
  props.selection?.kind === 'episode' ? props.selection.episodeId : null
)
const {
  inspection,
  isLoading: isInspectionLoading,
  error: inspectionError,
} = useMediaInspection(() => inspectionEpisodeId.value)

const selectedUnitEpisode = computed(() => {
  const selection = props.selection
  if (selection?.kind !== 'episode') return null
  return detail.value?.episodes.find(item => item.id === selection.episodeId && item.seasonNumber === selection.seasonNumber) ?? null
})

const selectedUnitSeasonEpisodes = computed(() =>
  props.selection?.kind === 'season' ? (seasonsMap.value.get(props.selection.seasonNumber) ?? []) : []
)

const seasonNfoCount = computed(() => 1 + selectedUnitSeasonEpisodes.value.length)
const directWrite = computed(() => {
  if (props.selection?.kind === 'episode') return props.labels.nfoDirectEpisode
  if (props.selection?.kind === 'season') {
    return props.labels.nfoDirectSeason.replace('{count}', String(seasonNfoCount.value))
  }
  return ''
})

const seasonName = (number: number) => (props.labels.seasonFormat || 'Season {n}').replace('{n}', String(number))
const { draft, draftIsDirty, resetDraft, refreshDraft, markSaved } = useTVEditDraft(() => props.selection, () => detail.value, seasonName)

function toggleTVLock(field: string) {
  draft.value.lockedFields = draft.value.lockedFields.includes(field)
    ? draft.value.lockedFields.filter(value => value !== field)
    : [...draft.value.lockedFields, field]
}

async function openCandidateComparison() {
  if (!showId.value || isSaving.value) return
  try {
    candidateComparison.value = await api.tvCandidateComparison(showId.value, draft.value.title || detail.value?.show.titleHint || '', detail.value?.metadata.year ?? detail.value?.show.yearHint ?? undefined)
    showCandidateComparison.value = true
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : props.labels.errorApplyCandidate
  }
}
const nfoWarning = computed(() => {
  const selection = props.selection
  return selection && detail.value?.nfoWarnings?.some(item => item.kind === selection.kind &&
    (selection.kind === 'show' || (selection.seasonNumber === item.seasonNumber &&
      (selection.kind === 'season' || selection.episodeId === item.mediaItemId))))
})
const sharedSeasonNfo = computed(() => props.selection?.kind === 'season' &&
  detail.value?.sharedSeasonNumbers?.includes(props.selection.seasonNumber))
const selectedUnitTitle = computed(() =>
  selectedUnitEpisode.value ? `${formatEpisodeCode(selectedUnitEpisode.value)} · ${draft.value.title}` : draft.value.title,
)
const scopeLabel = computed(() => {
  if (selectedUnitEpisode.value) return formatEpisodeCode(selectedUnitEpisode.value)
  return props.selection?.kind === 'season' ? seasonName(props.selection.seasonNumber) : props.labels.tvSeries
})

const selectedUnitPath = computed(() =>
  selectedUnitEpisode.value?.relativePath || detail.value?.show.relativePath || ''
)

const totalFileSize = computed(() => {
  if (!detail.value?.episodes) return 0
  return detail.value.episodes.reduce((acc, ep) => acc + (ep.fileSize || 0), 0)
})

const selectedUnitSize = computed(() =>
  selectedUnitEpisode.value?.fileSize ??
  (props.selection?.kind === 'season' ? selectedUnitSeasonEpisodes.value.reduce((total, item) => total + item.fileSize, 0) : totalFileSize.value)
)

const scopedEpisodes = computed(() => {
  if (props.selection?.kind === 'season') return selectedUnitSeasonEpisodes.value
  if (selectedUnitEpisode.value) return [selectedUnitEpisode.value]
  return detail.value?.episodes ?? []
})

const scopedArtwork = computed(() => {
  const assets = detail.value?.artwork ?? []
  if (!props.selection || props.selection.kind === 'show') {
    return assets.filter(asset => {
      const parts = asset.relativePath.split('/')
      return !parts.some(p => /^season\s*\d+/i.test(p) || /^specials$/i.test(p))
    })
  }

  if (props.selection.kind === 'season') {
    const sNum = props.selection.seasonNumber
    const sPadded = String(sNum).padStart(2, '0')
    const sRaw = String(sNum)
    const isSpecial = sNum === 0
    const seasonDirRegex = new RegExp(`^season\\s*(${sRaw}|${sPadded})$`, 'i')

    return assets.filter(asset => {
      const filename = asset.relativePath.split('/').pop()?.toLowerCase() || ''
      const parts = asset.relativePath.split('/')
      const inSeasonDir = parts.some(p => seasonDirRegex.test(p) || (isSpecial && /^specials$/i.test(p)))
      if (inSeasonDir) return true

      if (isSpecial) {
        return filename.includes('specials') || filename.includes('season00') || filename.includes('season-00')
      }
      return (
        filename.startsWith(`season${sPadded}`) ||
        filename.startsWith(`season${sRaw}`) ||
        filename.startsWith(`season-${sPadded}`) ||
        filename.startsWith(`season-${sRaw}`)
      )
    })
  }

  const episode = selectedUnitEpisode.value
  if (!episode) return []
  const episodeFilename = episode.relativePath.split('/').pop() || ''
  const episodeBase = episodeFilename.replace(/\.[^/.]+$/, '').toLowerCase()

  return assets.filter(asset => {
    const filename = (asset.relativePath.split('/').pop() || '').toLowerCase()
    return filename.startsWith(episodeBase)
  })
})

function findTVArtworkUrl(keywords: string[]): string | undefined {
  const assets = detail.value?.artwork ?? []
  const match = assets.find(asset => {
    const filename = asset.relativePath.split('/').pop()?.toLowerCase() || ''
    const nameWithoutExt = filename.replace(/\.[^/.]+$/, '')
    return keywords.some(k => nameWithoutExt === k.toLowerCase() || nameWithoutExt.includes(k.toLowerCase()))
  })
  if (match && detail.value) {
    return api.tvArtworkUrl(detail.value.show.id, match.id)
  }
  return undefined
}

const resolvedPosterUrl = computed(() => findTVArtworkUrl(['poster', 'cover', 'folder']) || detail.value?.metadata.posterUrl || '')
const localBackdropUrl = computed(() => findTVArtworkUrl(['fanart', 'backdrop', 'background', 'keyart']) || '')
const resolvedBackdropUrl = computed(() => localBackdropUrl.value || detail.value?.metadata.backdropUrl || '')
const resolvedLogoUrl = computed(() => {
  if (!detail.value) return ''
  const { show, artwork } = detail.value
  if (props.selection?.kind === 'season') {
    const seasonLogo = scopedArtwork.value.find(logoArtworkKind)
    if (seasonLogo) return api.tvArtworkUrl(show.id, seasonLogo.id)
  }
  const showDirectory = show.relativePath === '.' || !show.relativePath ? '' : show.relativePath + '/'
  const logo = artwork.find(asset => {
    const directory = asset.relativePath.slice(0, asset.relativePath.lastIndexOf('/') + 1)
    return directory === showDirectory && logoArtworkKind(asset)
  })
  return logo ? api.tvArtworkUrl(show.id, logo.id) : ''
})
const resolvedBannerUrl = computed(() => findTVArtworkUrl(['banner']) || '')

const seasonPosterUrl = computed(() => {
  const sNum = props.selection?.kind === 'episode' ? selectedUnitEpisode.value?.seasonNumber : props.selection?.kind === 'season' ? props.selection.seasonNumber : null
  if (sNum !== null && sNum !== undefined) {
    const sPadded = String(sNum).padStart(2, '0')
    const sRaw = String(sNum)
    const isSpecial = sNum === 0
    const seasonPosterAsset = (detail.value?.artwork ?? []).find(a => {
      const fn = (a.relativePath.split('/').pop() || '').toLowerCase()
      if (isSpecial) return (fn.includes('specials') || fn.includes('season00')) && fn.includes('poster')
      return (
        (fn.startsWith(`season${sPadded}`) || fn.startsWith(`season${sRaw}`) || fn.startsWith(`season-${sPadded}`) || fn.startsWith(`season-${sRaw}`)) &&
        (fn.includes('poster') || fn.includes('cover') || fn.endsWith('.jpg') || fn.endsWith('.png'))
      )
    })
    if (seasonPosterAsset && detail.value) {
      return api.tvArtworkUrl(detail.value.show.id, seasonPosterAsset.id)
    }
  }
  return resolvedPosterUrl.value
})

const currentContextPosterUrl = computed(() => {
  if (props.selection?.kind === 'episode') {
    const episode = selectedUnitEpisode.value
    if (episode) {
      const epBase = (episode.relativePath.split('/').pop() || '').replace(/\.[^/.]+$/, '').toLowerCase()
      const thumbAsset = (detail.value?.artwork ?? []).find(a => {
        const fn = (a.relativePath.split('/').pop() || '').toLowerCase()
        return fn.startsWith(epBase) && (fn.includes('thumb') || fn.includes('poster'))
      })
      if (thumbAsset && detail.value) {
        return api.tvArtworkUrl(detail.value.show.id, thumbAsset.id)
      }
      const remoteStill = remoteEpisode(episode)?.stillUrl
      if (remoteStill) return remoteStill
    }
    return seasonPosterUrl.value || resolvedPosterUrl.value
  }

  if (props.selection?.kind === 'season') {
    return seasonPosterUrl.value || resolvedPosterUrl.value
  }

  return resolvedPosterUrl.value
})

const currentContextBackdropUrl = computed(() => {
  if (props.selection?.kind === 'season') {
    const sNum = props.selection.seasonNumber
    const sPadded = String(sNum).padStart(2, '0')
    const seasonFanartAsset = (detail.value?.artwork ?? []).find(a => {
      const fn = (a.relativePath.split('/').pop() || '').toLowerCase()
      return (fn.startsWith(`season${sPadded}`) || fn.startsWith(`season${sNum}`)) && (fn.includes('fanart') || fn.includes('backdrop'))
    })
    if (seasonFanartAsset && detail.value) {
      return api.tvArtworkUrl(detail.value.show.id, seasonFanartAsset.id)
    }
  }
  return localBackdropUrl.value
})

const currentContextBannerUrl = computed(() => {
  if (props.selection?.kind === 'season') {
    const sNum = props.selection.seasonNumber
    const sPadded = String(sNum).padStart(2, '0')
    const seasonBannerAsset = (detail.value?.artwork ?? []).find(a => {
      const fn = (a.relativePath.split('/').pop() || '').toLowerCase()
      return (fn.startsWith(`season${sPadded}`) || fn.startsWith(`season${sNum}`)) && fn.includes('banner')
    })
    if (seasonBannerAsset && detail.value) {
      return api.tvArtworkUrl(detail.value.show.id, seasonBannerAsset.id)
    }
  }
  return resolvedBannerUrl.value
})

const { raw, unreadable, reload: loadNfoRaw } = useNfoRaw(
  () => props.selection && tvScopeKey(props.selection),
  () => api.tvNfoRaw(props.selection!.showId, props.selection!),
)
watch(activeTab, tab => {
  if (tab === 'nfo') void loadNfoRaw()
})

const castList = computed<DisplayCastMember[]>(() =>
  (detail.value?.metadata.cast ?? []).map((person, index) => ({
    id: `cast-${index}-${person.name}`,
    name: person.name,
    role: person.role,
    avatar: person.profileUrl,
  }))
)

const seasonsMap = computed(() => {
  if (!detail.value) return new Map<number, api.TVEpisode[]>()
  const map = new Map<number, api.TVEpisode[]>()
  for (const ep of detail.value.episodes) {
    const list = map.get(ep.seasonNumber) ?? []
    list.push(ep)
    map.set(ep.seasonNumber, list)
  }
  return map
})

const metadataByEpisode = computed(() => {
  const entries = detail.value?.metadata.episodes ?? []
  return new Map(entries.map(episode => [`${episode.seasonNumber}:${episode.episodeNumber}`, episode]))
})

function remoteEpisode(ep: api.TVEpisode) {
  return metadataByEpisode.value.get(`${ep.seasonNumber}:${ep.episodeStart}`)
}

function episodeTitle(ep: api.TVEpisode): string {
  return remoteEpisode(ep)?.title || ep.titleHint || ep.relativePath.split('/').pop() || ''
}

function formatEpisodeCode(ep: api.TVEpisode): string {
  const s = String(ep.seasonNumber).padStart(2, '0')
  const e = String(ep.episodeStart).padStart(2, '0')
  return `S${s}E${e}`
}

function hasTarget(result: api.TVShowDetail, selection: api.TVSelection) {
  if (selection.kind === 'show') return true
  return result.episodes.some(episode =>
    episode.seasonNumber === selection.seasonNumber &&
    (selection.kind === 'season' || episode.id === selection.episodeId),
  )
}

async function loadDetail(id: number, preserveDraft = false) {
  const generation = selectionGeneration
  const requestSequence = ++detailRequestSequence
  isLoading.value = true
  error.value = null
  try {
    const result = await requestTVShowDetail(id, undefined, 'inspector')
    if (disposed || generation !== selectionGeneration || requestSequence !== detailRequestSequence || props.selection?.showId !== id) return
    const selection = props.selection
    availability.value = hasTarget(result, selection) ? 'ready' : 'missing'
    detail.value = result
    initializingScope = false
    if (preserveDraft) {
      refreshDraft()
      if (draftIsDirty.value) isEditing.value = true
    } else resetDraft()
    if (result.episodes.length) {
      selectedEpisodeId.value = result.episodes[0].id
    }
  } catch (caught) {
    if (disposed || generation !== selectionGeneration || requestSequence !== detailRequestSequence) return
    availability.value = caught instanceof RequestError && caught.status === 404 ? 'missing' : 'uncertain'
    error.value = caught instanceof Error ? caught.message : props.labels.errorLoadShow
  } finally {
    if (requestSequence === detailRequestSequence) isLoading.value = false
  }
}

const { retry: retryScanRefresh } = useInspectorScanRefresh(
  () => props.scanRevision,
  // Artwork/file workshops own preview and mutation state: defer until leaving them.
  () => isEditing.value || draftIsDirty.value || isSaving.value || isLoading.value ||
    showScraperModal.value || !!writePlan.value || activeTab.value === 'artwork' || activeTab.value === 'files',
  async (canApply, signal, isCurrent) => {
    const id = showId.value
    const selection = props.selection
    const generation = selectionGeneration
    if (!id || !selection) return
    const sequence = detailRequestSequence
    availability.value = 'checking'
    try {
      const result = await requestTVShowDetail(id, signal, 'inspector')
      if (!isCurrent() || signal.aborted || sequence !== detailRequestSequence || showId.value !== id) return
      if (generation !== selectionGeneration) return
      const missing = !hasTarget(result, selection)
      availability.value = missing ? 'missing' : 'ready'
      if (initializingScope && !missing) {
        initializingScope = false
        detail.value = result
        refreshDraft()
        if (draftIsDirty.value) isEditing.value = true
        error.value = null
        return
      }
      if (!canApply()) {
        if (detail.value) {
          // Keep the editor's metadata, but disclose the latest file set before a direct write.
          detail.value = {
            ...detail.value, show: result.show, episodes: result.episodes, writable: result.writable,
            nfoWarnings: result.nfoWarnings, sharedSeasonNumbers: result.sharedSeasonNumbers,
          }
        }
        return
      }
      if (missing) {
        detail.value = null
        resetDraft()
        return
      }
      detail.value = result
      error.value = null
      resetDraft()
      void loadNfoRaw()
    } catch (caught) {
      if (!isCurrent() || generation !== selectionGeneration || sequence !== detailRequestSequence || showId.value !== id) return
      availability.value = caught instanceof RequestError && caught.status === 404 ? 'missing' : 'uncertain'
      if (!canApply() || availability.value !== 'missing') return
      detail.value = null
      resetDraft()
      error.value = caught instanceof Error ? caught.message : 'Unable to refresh details'
    }
  },
)

const seasonJob = useTVSeasonJob(
  () => props.selection?.kind === 'season' ? props.selection : null,
  () => props.csrfToken,
  () => availability.value !== 'ready' || isSaving.value || isLoading.value ||
    sharedSeasonNfo.value || !detail.value?.writable || detail.value?.metadata.provider !== 'tmdb' || !detail.value?.metadata.providerId,
  () => { retryScanRefresh(); emit('metadataSaved') },
)

watch([
  showId,
  () => props.selection?.kind,
  () => props.selection && props.selection.kind !== 'show' ? props.selection.seasonNumber : null,
  inspectionEpisodeId,
], (_, previous) => {
  const selection = props.selection
  seasonPanelOpen.value = false
  showScraperModal.value = false
  writePlan.value = null
  savedMessage.value = ''
  error.value = null
  selectionGeneration++
  if (selection?.kind === 'episode') selectedEpisodeId.value = selection.episodeId
  outcome.value = null
  if (previous.length && previous[0] === selection?.showId) {
    // The inspector stays mounted across same-show navigation. Invalidate both
    // successful and failed old checks and queue one check for the new target.
    initializingScope = true
    availability.value = 'checking'
    retryScanRefresh()
  }
}, { immediate: true, flush: 'sync' })

watch(showId, id => {
  selectionGeneration++
  initializingScope = false
  availability.value = id ? 'checking' : 'ready'
  isEditing.value = false
  isLocked.value = false
  detail.value = null
  if (id) {
    if (props.activeTab === undefined) localActiveTab.value = 'overview'
    loadDetail(id, true)
  } else {
    detailRequestSequence += 1
    isLoading.value = false
  }
}, { immediate: true })

function selectTab(tab: InspectorTab) {
  localActiveTab.value = tab
  emit('selectTab', tab)
}

function cancelEditing() {
  if (isSaving.value) return
  resetDraft()
  error.value = null
  isEditing.value = false
}

async function handleScrape(candidate?: api.Candidate) {
  const selection = props.selection
  if (!selection || !detail.value || !canWrite.value || isSaving.value || writePlan.value) return
  if (candidate && selection.kind !== 'show') return
  emit('writeIntent')
  if (selection.kind === 'show' && !candidate) {
    showScraperModal.value = true
    return
  }
  const target = { item: detail.value.show, title: [candidate?.title, selectedUnitPath.value, scopeLabel.value].filter(Boolean).join(' · ') }
  const generation = selectionGeneration
  const operation = ++mutationSequence
  isSaving.value = true
  error.value = null
  savedMessage.value = ''
  outcome.value = null
  try {
    const { showId } = selection
    const result = await nfoResult(selection.kind === 'show'
      ? api.selectTVShowCandidate(props.csrfToken, showId, candidate!.id, showNfoCount(detail.value.show))
      : selection.kind === 'season'
        ? api.scrapeTVSeason(props.csrfToken, showId, selection.seasonNumber, seasonNfoCount.value)
        : api.scrapeTVEpisode(props.csrfToken, showId, selection.seasonNumber, selection.episodeId))
    report(target, result, generation === selectionGeneration)
    if (disposed) return
    if (generation === selectionGeneration || !props.reportWrite) emit('metadataSaved')
    if (generation !== selectionGeneration) return
    isEditing.value = false
    void loadNfoRaw()
    await loadDetail(showId)
  } catch (caught) {
    if (generation !== selectionGeneration) return
    if (caught instanceof RequestError && caught.code === 'nfo_scope_changed') {
      await loadDetail(selection.showId, true)
    }
    if (generation === selectionGeneration) error.value = nfoMessage(caught, props.labels)
  } finally {
    if (generation === selectionGeneration) showScraperModal.value = false
    if (!disposed && operation === mutationSequence) isSaving.value = false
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

function startEditing() {
  savedMessage.value = ''
  isEditing.value = true
  if (activeTab.value !== 'overview') selectTab('overview')
}

function closePreview() {
  if (!isSaving.value) writePlan.value = null
}

watch([() => draft.value.title, () => draft.value.overview], () => {
  writePlan.value = null
}, { flush: 'sync' })

async function submitEdit(action: 'save' | 'preview' | 'apply') {
  const selection = props.selection
  if (!selection || !detail.value || isSaving.value || !canSave.value) return
  if (action !== 'save' && !canWrite.value) return
  const plan = writePlan.value
  if ((action === 'apply') !== !!plan) return
  emit('writeIntent')
  const target = { item: detail.value.show, title: selectedUnitPath.value + ' · ' + scopeLabel.value }
  const edit: api.TVEdit = { ...selection, title: draft.value.title.trim(), overview: draft.value.overview.trim() }
  const generation = selectionGeneration
  const current = () => !disposed && generation === selectionGeneration
  const operation = ++mutationSequence
  isSaving.value = true
  error.value = null
  savedMessage.value = ''
  try {
    if (action === 'preview') {
      previewOpener.value = document.activeElement instanceof HTMLElement ? document.activeElement : null
      const { items } = await api.previewTVNfoPlans(props.csrfToken, edit)
      if (!current()) return
      const preview = items[0]
      if (items.length !== 1 || !preview?.tvEdit || tvScopeKey(preview.tvEdit) !== tvScopeKey(edit)
        || preview.tvEdit.title !== edit.title || preview.tvEdit.overview !== edit.overview) {
        throw new Error(props.labels.tvPlanMismatch)
      }
      writePlan.value = preview
      return
    }
    outcome.value = null
    const result = plan ? await nfoResult(api.applyNfo(props.csrfToken, plan.id)) : null
    if (result) report(target, result, current())
    else {
      const savedLocks = detail.value.metadata.lockedFields || []
      const locksChanged = savedLocks.length !== draft.value.lockedFields.length ||
        savedLocks.some((field, index) => field !== draft.value.lockedFields[index])
      if (locksChanged) {
        await api.saveTVRecordMetadata(props.csrfToken, selection.showId, {
          ...detail.value.metadata,
          showId: selection.showId,
          title: selection.kind === 'show' ? draft.value.title.trim() : detail.value.metadata.title,
          overview: selection.kind === 'show' ? draft.value.overview.trim() : detail.value.metadata.overview,
          lockedFields: [...draft.value.lockedFields],
          seasons: detail.value.metadata.seasons || [],
          episodes: detail.value.metadata.episodes || [],
        })
      }
      if (selection.kind !== 'show' || !locksChanged) await api.saveTVMetadata(props.csrfToken, edit)
    }
    if (disposed) return
    markSaved(selection)
    if (!plan || current() || !props.reportWrite) emit('metadataSaved')
    if (!current()) return
    writePlan.value = null
    if (plan) void loadNfoRaw()
    await loadDetail(selection.showId)
    if (!current()) return
    if (!error.value) isEditing.value = false
    if (!plan) savedMessage.value = props.labels.tvLibrarySaved
  } catch (caught) {
    if (!current()) return
    writePlan.value = null
    if (plan) void loadNfoRaw()
    error.value = nfoMessage(caught, props.labels)
  } finally {
    if (!disposed && operation === mutationSequence) isSaving.value = false
  }
}

const seasonPanelProps = computed(() => {
  const selection = props.selection
  if (selection?.kind !== 'season') return null
  return {
    scopeKey: `${selection.showId}:${selection.seasonNumber}`,
    history: seasonJob.history.value,
    result: seasonJob.result.value,
    verified: seasonJob.verified.value,
    busy: seasonJob.busy.value,
    loading: seasonJob.loading.value,
    canStart: seasonJob.canStart.value,
    canRetry: seasonJob.canRetry.value,
    error: seasonJob.error.value,
    mutationUncertain: seasonJob.mutationUncertain.value,
    labels: props.labels,
  }
})
const seasonPanelEvents = {
  start: seasonJob.start,
  retry: seasonJob.retry,
  cancel: seasonJob.cancel,
  refresh: seasonJob.refresh,
  select: seasonJob.select,
}

const primaryHeroAction = computed(() => activeTab.value === 'overview' || activeTab.value === 'cast')
const heroAssets = computed(() => {
  const items = [
    { label: 'NFO', ok: !!raw.value?.exists },
    { label: props.labels.poster, ok: Boolean(currentContextPosterUrl.value) },
    { label: props.labels.backdrop, ok: Boolean(currentContextBackdropUrl.value || resolvedBackdropUrl.value || currentContextBannerUrl.value) },
  ]
  if (props.selection?.kind === 'show') {
    items.push({ label: props.labels.logo || 'Logo', ok: Boolean(resolvedLogoUrl.value) })
  }
  return items
})
const headerVisible = computed(() => Boolean(detail.value && !isLoading.value && detail.value.show.id === showId.value))
const canSave = computed(() => !mutationsBlocked.value && !nfoWarning.value && !!draft.value.title.trim())
const canWrite = computed(() => Boolean(detail.value?.writable && !mutationsBlocked.value && !sharedSeasonNfo.value))
</script>

<template>
  <main class="inspector-workspace" :aria-label="labels.tvShowDetails">
    <template v-if="!headerVisible">
      <button v-if="showId" class="inspector-back btn btn-outline" type="button" @click="emit('close')">‹ {{ labels.backToList }}</button>
      <InspectorToolbar :active-tab="activeTab" :has-detail="false" :labels="labels" @select-tab="selectTab" />
    </template>

    <div v-if="availability !== 'ready'" class="read-only-banner" role="alert">
      {{ availability === 'missing' ? (labels.scanTargetMissing || 'This selection is no longer in the library. Your unsaved input is retained; writes are disabled.') : (labels.scanTargetUncertain || 'Checking selection availability. Unsaved input is retained; writes are disabled until verified.') }}
      <button v-if="availability !== 'checking'" class="btn btn-outline" type="button" @click="retryScanRefresh">{{ labels.retry || 'Retry' }}</button>
    </div>

    <NfoWriteStatus v-if="outcome" :outcome="outcome" :labels="labels"
      :disabled="!canWrite || isSaving || !!writePlan" @retry="retryWrite" @dismiss="outcome = null" />
    <div v-if="savedMessage" role="status" class="saved-message">{{ savedMessage }}</div>
    <div v-if="nfoWarning" role="alert" class="read-only-banner">{{ labels.tvNfoUnreadable }}</div>
    <div v-if="sharedSeasonNfo" role="alert" class="read-only-banner">{{ labels.tvSharedSeasonNfo }}</div>
    <div v-if="error" role="alert" class="inspector-error">
      {{ error }}
    </div>

    <div v-if="detail && !detail.writable" class="read-only-banner">
      {{ labels.tvReadOnly }}
    </div>

    <div v-if="!showId" class="no-selection-state">
      <svg class="no-sel-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
        <rect x="2" y="4" width="20" height="16" rx="2" />
        <path d="M8 4v16M16 4v16M2 12h20" />
      </svg>
      <p>{{ labels.selectShow }}</p>
    </div>

    <div v-else-if="isLoading" class="loading-state">
      <div class="loading-spinner"></div>
      <p>{{ labels.loading }}</p>
    </div>

    <div v-else-if="error && !headerVisible && showId && selection?.kind !== 'season'" class="error-state">
      <svg class="error-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
        <circle cx="12" cy="12" r="9" />
        <path d="M12 8v4M12 16h.01" />
      </svg>
      <p>{{ labels.errorLoadShow || 'Unable to load TV show details.' }}</p>
    </div>

    <div v-else-if="detail || selection?.kind === 'season'" class="inspector-content">

      <TVSeasonJobPanel v-if="seasonPanelProps && !headerVisible"
        v-bind="seasonPanelProps" v-on="seasonPanelEvents" />
      <template v-if="detail && headerVisible">
        <TVInspectorHero
          :selection="selection"
          :detail="detail"
          v-model:title="draft.title"
          :saving="isSaving"
          :is-editing="isEditing"
          :resolved-poster-url="currentContextPosterUrl"
          :backdrop-url="currentContextBackdropUrl || resolvedBackdropUrl || currentContextBannerUrl"
          :selected-unit-title="selectedUnitTitle"
          :selected-unit-episode="selectedUnitEpisode"
          :selected-unit-season-episodes="selectedUnitSeasonEpisodes"
          :inspection="inspection"
          :inspection-loading="isInspectionLoading"
          :inspection-error="inspectionError"
          :locked-fields="draft.lockedFields"
          :labels="labels"
          @toggle-lock="toggleTVLock"
        >
          <template #actions>
            <span v-if="isEditing && !draft.title.trim()" role="alert">{{ labels.tvTitleRequired }}</span>
            <div class="tv-hero-actions">
              <button v-if="isEditing" class="tv-edit-action btn btn-primary" :disabled="isSaving || !canSave" @click="submitEdit('save')">{{ labels.saveToLibrary }}</button>
              <button v-if="isEditing" class="tv-edit-action btn btn-outline" :disabled="isSaving || !canSave || !canWrite" @click="submitEdit('preview')">{{ labels.previewTvNfo }}</button>
              <button v-if="isEditing" class="tv-edit-action btn btn-outline" :disabled="isSaving" @click="cancelEditing">{{ labels.cancel }}</button>
              <button :class="['btn', isEditing || seasonPanelOpen || !primaryHeroAction ? 'btn-outline' : 'btn-primary', { 'direct-scrape': directWrite }]" :disabled="isSaving || !canWrite" @click="handleScrape()">
                <span>{{ labels.scrape }}</span>
                <small v-if="directWrite">{{ directWrite }}</small>
              </button>
              <button v-if="!isEditing" class="btn btn-outline" :disabled="isSaving || mutationsBlocked" @click="startEditing">{{ labels.edit }}</button>
              <button class="btn btn-outline" :disabled="isSaving || mutationsBlocked" @click="openCandidateComparison">{{ labels.tvCandidateComparison || 'Compare candidates' }}</button>
              <button v-if="!isEditing" class="btn btn-outline" :aria-pressed="isLocked" :title="labels.temporaryMetadataMarkerHelp" @click="isLocked = !isLocked">{{ labels.temporaryMetadataMarker }}</button>
              <button class="btn btn-outline" :disabled="isSaving || mutationsBlocked || selection?.kind !== 'show'" @click="showBatchPanel = true">{{ labels.tvBatchTitle || 'Batch fill' }}</button>
              <button v-if="selection?.kind === 'season'" class="btn btn-outline" aria-controls="season-jobs" :aria-expanded="seasonPanelOpen" @click="seasonPanelOpen = !seasonPanelOpen">{{ labels.tvJobTitle }}</button>
            </div>
          </template>
          <template #back>
            <button type="button" class="tv-back btn btn-outline" @click="emit('close')">‹ {{ labels.backToList }}</button>
          </template>
          <template #status>
            <HeroAssetStatus :items="heroAssets" :labels="labels" />
          </template>
        </TVInspectorHero>
        <InspectorToolbar :active-tab="activeTab" has-detail :labels="labels" @select-tab="selectTab" />
        <TVSeasonJobPanel v-if="seasonPanelProps" v-show="seasonPanelOpen" id="season-jobs"
          v-bind="seasonPanelProps" v-on="seasonPanelEvents" />
        <div class="inspector-tab-body" :class="{ 'inspector-tab-body--tool': activeTab !== 'overview' }">
          <TVOverviewTab
            v-if="activeTab === 'overview'"
            :selection="selection"
            :detail="detail"
            :draft="draft"
            :is-editing="isEditing"
            :selected-unit-episode="selectedUnitEpisode"
            :selected-unit-season-episodes="selectedUnitSeasonEpisodes"
            :saving="isSaving"
            @update:overview="draft.overview = $event"
            :selected-unit-path="selectedUnitPath"
            :selected-unit-size="selectedUnitSize"
            :seasons-map="seasonsMap"
            :selected-episode-id="selectedEpisodeId"
            :inspection="inspection"
            :inspection-loading="isInspectionLoading"
            :inspection-error="inspectionError"
            :labels="labels"
            :locks-disabled="!canWrite"
            @toggle-lock="toggleTVLock"
            @select-episode="emit('selectEpisode', { kind: 'episode', showId: detail.show.id, seasonNumber: $event.seasonNumber, episodeId: $event.id })"
            @update:selected-episode-id="selectedEpisodeId = $event"
          />

          <TVArtworkTab
            :inert="mutationsBlocked"
            v-else-if="activeTab === 'artwork'"
            :show-id="detail.show.id"
            :selection="selection"
            :poster-url="currentContextPosterUrl"
            :backdrop-url="currentContextBackdropUrl"
            :logo-url="resolvedLogoUrl"
            :banner-url="currentContextBannerUrl"
            :season-poster-url="seasonPosterUrl"
            :scoped-artwork="scopedArtwork"
            :csrf-token="csrfToken"
            :writable="detail.writable && !mutationsBlocked"
            :labels="labels"
            :episode-title-text="selectedUnitEpisode ? `${formatEpisodeCode(selectedUnitEpisode)} - ${episodeTitle(selectedUnitEpisode)}` : ''"
            @applied="retryScanRefresh"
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
            :labels="labels"
            :read-only="!detail.writable || isEditing"
            :disabled="!canWrite || !canSave || isSaving"
            @save-to-nfo="submitEdit('preview')"
          />

          <TVFileAuditTab
            :inert="mutationsBlocked"
            v-else-if="activeTab === 'files'"
            :show-id="showId"
            :episodes="scopedEpisodes"
            :disabled="mutationsBlocked || isSaving"
            :read-only="!detail.writable || detail.writeBlocked === true"
            :scan-revision="scanRevision"
            :selection="selection"
            :inspection="inspection"
            :inspection-loading="isInspectionLoading"
            :inspection-error="inspectionError"
            :labels="labels"
            :csrf-token="csrfToken"
          />
        </div>
      </template>
    </div>

    <MobileEditActions v-if="headerVisible && isEditing"
      :save-label="isSaving ? labels.saving : labels.saveToLibrary"
      :preview-label="labels.previewTvNfo" :preview-disabled="!canWrite"
      :cancel-label="labels.cancel" :writable="canSave" :saving="isSaving"
      @save="submitEdit('save')" @preview="submitEdit('preview')" @cancel="cancelEditing"
    />

    <NfoPreview v-if="writePlan" :plan="writePlan" :labels="labels" :applying="isSaving"
      :return-focus="previewOpener"
      :scope="scopeLabel" :disabled="!canSave || !canWrite" @apply="submitEdit('apply')" @close="closePreview" />

    <ScraperModal
      v-if="showScraperModal && showId && detail"
      :item-id="showId"
      :item-title="detail.metadata.title || detail.show.titleHint"
      :item-year="detail.metadata.year ?? detail.show.yearHint"
      :labels="labels"
      :show="detail.show"
      :disabled="!canWrite || isSaving"
      @close="showScraperModal = false"
      @select="handleScrape"
    />

    <TVCandidateComparison
      v-if="showCandidateComparison && candidateComparison"
      :local="candidateComparison.local"
      :items="candidateComparison.items"
      :locked-fields="candidateComparison.lockedFields"
      :labels="labels"
      @close="showCandidateComparison = false"
    />
    <TVBatchPanel
      v-if="showBatchPanel && showId"
      :show-id="showId"
      :csrf-token="props.csrfToken"
      :labels="labels"
      @close="showBatchPanel = false"
    />
  </main>
</template>

<style scoped>
.inspector-workspace {
  flex: 1;
  display: flex;
  flex-direction: column;
  height: 100%;
  background: var(--surface-container-lowest, #070d1f);
  overflow-x: hidden;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  position: relative;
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

.saved-message {
  padding: 8px 16px;
  font-size: 13px;
  color: var(--success);
}

.inspector-error {
  padding: 10px 16px;
  background: rgba(255, 77, 79, 0.15);
  border-bottom: 1px solid rgba(255, 77, 79, 0.3);
  color: #ff4d4f;
  font-size: 13px;
}

.read-only-banner {
  padding: 8px 16px;
  background: rgba(250, 173, 20, 0.15);
  border-bottom: 1px solid rgba(250, 173, 20, 0.3);
  color: #faad14;
  font-size: 12px;
}

.no-selection-state,
.loading-state,
.error-state {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 16px;
  color: var(--outline, #908fa0);
}

.error-state {
  color: #ff8f8f;
  text-align: center;
  padding: 24px;
}

.error-icon {
  width: 42px;
  height: 42px;
  opacity: 0.8;
}

.no-sel-icon {
  width: 48px;
  height: 48px;
  opacity: 0.3;
}

.loading-spinner {
  width: 32px;
  height: 32px;
  border: 3px solid var(--outline-variant, #2e3447);
  border-top-color: var(--primary, #c0c1ff);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.tv-hero-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.direct-scrape { flex-direction: column; gap: 1px; min-height: 44px; }
.direct-scrape small { font-weight: 500; }
.tv-back { display: none; }
@media (max-width: 760px) { .tv-edit-action { display: none; } .tv-back { display: inline-flex; align-self: flex-start; } }

</style>
