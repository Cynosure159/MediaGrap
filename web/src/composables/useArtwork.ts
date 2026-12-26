import { computed, onScopeDispose, reactive, shallowRef } from 'vue'
import * as api from '@/api/library'

export function useArtwork(
  itemId: () => number,
  csrfToken: () => string,
  hasExistingArtwork: (kind: api.ArtworkCandidate['kind']) => boolean = () => false,
) {
  const candidates = shallowRef<api.ArtworkCandidate[]>([])
  const plan = shallowRef<api.ArtworkPlan | null>(null)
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
    const order: api.ArtworkCandidate['kind'][] = ['poster', 'fanart', 'clearlogo', 'clearart', 'discart', 'banner', 'landscape']
    return order.map(kind => ({ kind, items: candidates.value.filter(candidate => candidate.kind === kind) })).filter(group => group.items.length > 0)
  })

  function selectDefaultsForMissingArtwork() {
    for (const key of Object.keys(selected)) delete selected[key]
    for (const group of groups.value) {
      if (!hasExistingArtwork(group.kind) && group.items[0]) {
        selected[group.kind] = group.items[0].id
      }
    }
  }

  async function load() {
    const generation = pollGeneration
    isLoading.value = true
    error.value = null
    try {
      const result = await api.artworkCandidates(itemId())
      if (generation !== pollGeneration) return
      candidates.value = result.items
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to load artwork candidates'
    } finally {
      if (generation === pollGeneration) isLoading.value = false
    }
  }

  async function scrape() {
    const generation = pollGeneration
    isLoading.value = true
    error.value = null
    try {
      const result = await api.scrapeArtworkCandidates(csrfToken(), itemId())
      if (generation !== pollGeneration) return
      candidates.value = result.items
      selectDefaultsForMissingArtwork()
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to scrape artwork candidates'
    } finally {
      if (generation === pollGeneration) isLoading.value = false
    }
  }

	function select(candidate: { id: string; kind: string }) {
		if (!groups.value.some(group => group.kind === candidate.kind)) return
    selected[candidate.kind] = selected[candidate.kind] === candidate.id ? '' : candidate.id
  }

  async function preview() {
    const selections = Object.entries(selected).filter(([, id]) => id).map(([kind, candidateId]) => ({ kind: kind as api.ArtworkCandidate['kind'], candidateId }))
    if (selections.length === 0) {
      error.value = 'Select at least one artwork candidate'
      return
    }
    const generation = pollGeneration
    error.value = null
    try {
      const nextPlan = await api.previewArtworkSelection(csrfToken(), itemId(), selections)
      if (generation === pollGeneration) plan.value = nextPlan
    } catch (caught) {
      if (generation !== pollGeneration) return
      error.value = caught instanceof Error ? caught.message : 'Unable to preview artwork'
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
      const queued = await api.applyArtwork(csrfToken(), plan.value.id, controller.signal)
      if (generation !== pollGeneration || controller.signal.aborted) return
      plan.value = queued
      const id = queued.id
      const poll = async () => {
        pollTimer = undefined
        if (generation !== pollGeneration || controller.signal.aborted) return
        try {
          const latest = await api.getArtworkPlan(id, controller.signal)
          if (generation !== pollGeneration || controller.signal.aborted) return
          plan.value = latest
          if (latest.state === 'queued' || latest.state === 'running') {
            pollTimer = setTimeout(poll, 800)
          } else {
            pollAbort = undefined
          }
        } catch {
          if (generation !== pollGeneration || controller.signal.aborted) return
          // Keep the queued result visible. The next explicit refresh can recover status.
        }
      }
      pollTimer = setTimeout(poll, 800)
    } catch (caught) {
      if (generation !== pollGeneration || controller.signal.aborted) return
      error.value = caught instanceof Error ? caught.message : 'Unable to queue artwork download'
    } finally {
      if (generation === pollGeneration) isApplying.value = false
    }
  }

  async function retryIndex() {
    if (!plan.value || plan.value.state !== 'applied' || plan.value.indexState !== 'pending') return false
    isApplying.value = true
    error.value = null
    try {
      plan.value = await api.retryArtworkIndex(csrfToken(), plan.value.id)
      return plan.value.indexState === 'updated'
    } catch (caught) {
      error.value = caught instanceof Error ? caught.message : 'Unable to refresh artwork index'
      return false
    } finally {
      isApplying.value = false
    }
  }

  function closePlan() {
    cancelPolling()
    isApplying.value = false
    plan.value = null
  }
  onScopeDispose(cancelPolling)

  return { candidates, groups, selected, plan, error, isLoading, isApplying, load, scrape, select, preview, apply, retryIndex, closePlan }
}
