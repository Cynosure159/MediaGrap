import { computed, onScopeDispose, shallowRef, watch } from 'vue'
import * as api from '@/api/library'

export type TVSeasonScope = { showId: number; seasonNumber: number }
const active = (job: api.Job) => ['queued', 'running'].includes(job.state)

// One scoped list (20 summaries) and one exact result per serialized polling cycle.
// Mutations are never aborted/replayed on navigation: their outcome may be durable.
export function useTVSeasonJob(
  scope: () => TVSeasonScope | null,
  csrf: () => string,
  blocked: () => boolean,
  terminal: () => void,
) {
  const history = shallowRef<api.TVJobSummary[]>([])
  const result = shallowRef<api.TVJobResult | null>(null)
  const selectedId = shallowRef<number | null>(null)
  const verified = shallowRef(false)
  const error = shallowRef<string | null>(null)
  const mutationUncertain = shallowRef(false)
  const busy = shallowRef(false)
  const loading = shallowRef(false)
  const hasActive = computed(() => history.value.some(item => active(item.job)) || !!(result.value && active(result.value.job)))
  const canStart = computed(() => !!scope() && verified.value && !blocked() && !busy.value && !hasActive.value)
  const canRetry = computed(() => canStart.value && !!result.value?.retryEligible)
  let generation = 0
  let disposed = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  let reading = false
  let pending = false
  let observed = new Map<number, string>()

  function accept(value: api.TVJobResult, notify = true) {
    result.value = value
    selectedId.value = value.job.id
    history.value = [value, ...history.value.filter(item => item.job.id !== value.job.id)].slice(0, 20)
    if (notify) observe([value])
  }

  function observe(values: api.TVJobSummary[]) {
    let changed = false
    for (const value of values) {
      const signature = `${value.job.state}:${value.job.retryCount ?? 0}:${value.job.updatedAt ?? ''}`
      if (!active(value.job) && observed.get(value.job.id) !== signature) changed = true
      observed.set(value.job.id, signature)
    }
    // The map is bounded to this scope's recent window and selected exact result.
    const retained = new Set([...history.value.map(item => item.job.id), selectedId.value])
    for (const id of observed.keys()) if (!retained.has(id)) observed.delete(id)
    if (changed) terminal()
  }

  async function refresh() {
    clearTimeout(timer)
    if (disposed || !scope()) return
    if (reading || busy.value) { pending = true; return }
    reading = true
    pending = false
    loading.value = true
    const currentScope = scope()!
    const token = generation
    const current = () => !disposed && token === generation
    controller = new AbortController()
    const signal = controller.signal
    const timeout = setTimeout(() => controller?.abort(), 15_000)
    let failed = false
    try {
      const list = await api.tvSeasonJobs(currentScope.showId, currentScope.seasonNumber, signal)
      if (!current() || signal.aborted) return
      const id = selectedId.value ?? list.items.find(item => active(item.job))?.job.id ?? list.items[0]?.job.id
      const exact = id === undefined ? null : await api.tvSeasonJob(id, signal)
      if (!current() || signal.aborted) return
      history.value = list.items
      if (exact) accept(exact, false)
      else result.value = null
      verified.value = true
      if (!mutationUncertain.value) error.value = null
      // Notify only after committing this read, using the fresher exact status.
      // A terminal callback is allowed to navigate away synchronously.
      observe(history.value)
    } catch (caught) {
      if (!current()) return
      verified.value = false
      error.value = caught instanceof Error ? caught.message : 'Request failed'
      failed = true
    } finally {
      clearTimeout(timeout)
      reading = false
      if (current()) loading.value = false
      if (!disposed && scope()) {
        timer = setTimeout(() => void refresh(), pending || !current() ? 0 : failed ? 30_000 : hasActive.value ? 2_000 : 10_000)
      }
    }
  }

  async function mutate(operation: 'start' | 'retry' | 'cancel') {
    if (busy.value || !scope()) return
    if (operation === 'start' && !canStart.value) return
    if (operation === 'retry' && !canRetry.value) return
    if (operation === 'cancel' && (!verified.value || !result.value || !active(result.value.job))) return
    const currentScope = scope()!
    const id = result.value?.job.id
    const token = generation
    busy.value = true
    error.value = null
    verified.value = false
    clearTimeout(timer)
    controller?.abort()
    // Reject any pre-mutation read; it must not restore stale eligibility.
    generation++
    const mutationGeneration = generation
    try {
      if (operation === 'cancel') await api.cancelJob(csrf(), id!)
      else {
        const value = operation === 'start'
          ? await api.enqueueTVSeasonJob(csrf(), currentScope.showId, currentScope.seasonNumber)
          : await api.retryTVSeasonJob(csrf(), id!)
        if (!disposed && generation === mutationGeneration) accept(value)
      }
      if (!disposed && generation === mutationGeneration) mutationUncertain.value = false
    } catch (caught) {
      if (!disposed && generation === mutationGeneration) {
        error.value = caught instanceof Error ? caught.message : 'Request failed'
        mutationUncertain.value = true
      }
    } finally {
      // Release this operation even if its original selection no longer exists.
      busy.value = false
      if (!disposed) {
        if (generation === token + 1) verified.value = false
        void refresh()
      }
    }
  }

  function select(id: number) {
    selectedId.value = id
    result.value = null
    verified.value = false
    generation++
    controller?.abort()
    void refresh()
  }
  watch(() => { const value = scope(); return value ? `${value.showId}:${value.seasonNumber}` : '' }, () => {
    generation++
    controller?.abort()
    clearTimeout(timer)
    history.value = []
    result.value = null
    selectedId.value = null
    verified.value = false
    error.value = null
    mutationUncertain.value = false
    loading.value = false
    observed = new Map()
    void refresh()
  }, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true; generation++; clearTimeout(timer); controller?.abort() })

  return { history, result, selectedId, verified, error, mutationUncertain, busy, loading, hasActive, canStart, canRetry,
    refresh, select, start: () => mutate('start'), retry: () => mutate('retry'), cancel: () => mutate('cancel') }
}
