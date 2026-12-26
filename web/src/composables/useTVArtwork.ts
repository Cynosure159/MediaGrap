import { computed, onScopeDispose, reactive, shallowRef } from 'vue'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'

export interface TVArtworkContext {
  scope: 'show' | 'season'
  seasonNumber?: number
}

export function useTVArtwork(
  showId: () => number,
  context: () => TVArtworkContext,
  csrfToken: () => string,
  hasExistingArtwork: (kind: api.TVArtworkCandidate['kind']) => boolean = () => false,
) {
  const candidates = shallowRef<api.TVArtworkCandidate[]>([])
  const plan = shallowRef<api.TVArtworkPlan | null>(null)
  const error = shallowRef<string | null>(null)
  const isLoading = shallowRef(false)
  const isApplying = shallowRef(false)
  const selected = reactive<Record<string, string>>({})
  let pollTimer: ReturnType<typeof setTimeout> | undefined
  let pollGeneration = 0
  let pollAbort: AbortController | undefined

  function cancelPolling() {
    pollGeneration++
    if (pollTimer !== undefined) clearTimeout(pollTimer)
    pollTimer = undefined
    pollAbort?.abort()
    pollAbort = undefined
  }

  const groups = computed(() => {
    const order: api.TVArtworkCandidate['kind'][] = context().scope === 'season'
      ? ['season_poster', 'season_banner', 'season_landscape']
      : ['poster', 'fanart', 'clearlogo', 'logo', 'clearart', 'banner', 'landscape', 'character']
    return order.map(kind => ({ kind, items: candidates.value.filter(candidate => candidate.kind === kind) })).filter(group => group.items.length > 0)
  })

  function selectDefaultsForMissingArtwork() {
    for (const key of Object.keys(selected)) delete selected[key]
    for (const group of groups.value) {
      if (!hasExistingArtwork(group.kind) && group.items[0]) selected[group.kind] = group.items[0].id
    }
  }

  async function load() {
    const generation = pollGeneration
    isLoading.value = true
    error.value = null
    try {
      const current = context()
      const result = await api.tvArtworkCandidates(showId(), current.scope, current.seasonNumber)
      if (generation !== pollGeneration) return
      candidates.value = result.items
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to load TV artwork candidates'
    } finally {
      if (generation === pollGeneration) isLoading.value = false
    }
  }

  async function scrape() {
    const generation = pollGeneration
    isLoading.value = true
    error.value = null
    try {
      const current = context()
      const result = await api.scrapeTVArtworkCandidates(csrfToken(), showId(), current.scope, current.seasonNumber)
      if (generation !== pollGeneration) return
      candidates.value = result.items
      selectDefaultsForMissingArtwork()
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to scrape TV artwork candidates'
    } finally {
      if (generation === pollGeneration) isLoading.value = false
    }
  }

	function select(candidate: { id: string; kind: string }) {
		if (!groups.value.some(group => group.kind === candidate.kind)) return
    selected[candidate.kind] = selected[candidate.kind] === candidate.id ? '' : candidate.id
  }

  async function preview() {
    const selections = Object.entries(selected).filter(([, candidateId]) => candidateId).map(([kind, candidateId]) => ({ kind: kind as api.TVArtworkCandidate['kind'], candidateId }))
    if (selections.length === 0) {
      error.value = 'Select at least one artwork candidate'
      return
    }
    const generation = pollGeneration
    error.value = null
    try {
      const current = context()
      const nextPlan = await api.previewTVArtworkSelection(csrfToken(), showId(), current.scope, current.seasonNumber, selections)
      if (generation === pollGeneration) plan.value = nextPlan
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to preview TV artwork'
    }
  }

  async function apply() {
    if (!plan.value) return
    cancelPolling()
    const generation = pollGeneration
    const controller = new AbortController()
    pollAbort = controller
    isApplying.value = true
    error.value = null
    try {
      const queued = await api.applyTVArtwork(csrfToken(), plan.value.id, controller.signal)
      if (generation !== pollGeneration || controller.signal.aborted) return
      plan.value = queued
      const id = queued.id
      const poll = async () => {
        pollTimer = undefined
        if (generation !== pollGeneration || controller.signal.aborted) return
        try {
          const latest = await api.getTVArtworkPlan(id, controller.signal)
          if (generation !== pollGeneration || controller.signal.aborted) return
          plan.value = latest
          if (latest.state === 'queued' || latest.state === 'running') {
            pollTimer = setTimeout(poll, 800)
          } else {
            pollAbort = undefined
          }
        } catch {
          if (generation !== pollGeneration || controller.signal.aborted) return
          // Keep the queued result visible until the next explicit status refresh.
        }
      }
      pollTimer = setTimeout(poll, 800)
    } catch (caught) {
      if (generation !== pollGeneration || controller.signal.aborted) return
      error.value = caught instanceof Error ? caught.message : 'Unable to queue TV artwork download'
    } finally {
      if (generation === pollGeneration) isApplying.value = false
    }
  }

  function closePlan() {
    cancelPolling()
    isApplying.value = false
    plan.value = null
  }
  async function retryIndex() {
    if (!plan.value || (plan.value.state !== 'applied' && plan.value.state !== 'failed') || plan.value.indexState !== 'pending' || plan.value.retryable === false) return false
    isApplying.value = true
    error.value = null
    try {
      plan.value = await api.retryTVArtworkIndex(csrfToken(), plan.value.id)
      return plan.value.indexState === 'updated'
    } catch (caught) {
      const data = caught instanceof RequestError ? caught.data as { plan?: api.TVArtworkPlan; retryable?: boolean } | undefined : undefined
      if (data?.plan) {
        plan.value = { ...data.plan, retryable: data.retryable ?? data.plan.retryable }
      } else {
        plan.value = null
      }
      error.value = caught instanceof Error ? caught.message : 'Unable to refresh TV artwork index'
      return false
    } finally {
      isApplying.value = false
    }
  }
  onScopeDispose(cancelPolling)

  return { groups, selected, plan, error, isLoading, isApplying, load, scrape, select, preview, apply, retryIndex, closePlan }
}
