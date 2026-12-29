import { getCurrentScope, onScopeDispose, shallowRef } from 'vue'
import * as api from '@/api/library'

function isAbortError(caught: unknown): boolean {
  return caught instanceof Error && caught.name === 'AbortError'
}

export function useOperations(csrfToken: () => string) {
  const jobs = shallowRef<api.Job[]>([])
  const audits = shallowRef<api.AuditEntry[]>([])
  const status = shallowRef<api.OperationsStatus | null>(null)
  const error = shallowRef<string | null>(null)
  const isLoading = shallowRef(false)
  const streamState = shallowRef<'connecting' | 'connected' | 'reconnecting'>('connecting')
  const testingTarget = shallowRef<string | null>(null)
  let events: EventSource | null = null
  let refreshTimer: number | null = null
  let disposed = false
  let allController: AbortController | null = null
  let jobController: AbortController | null = null
  let jobRequest: Promise<void> | null = null
  let jobRefreshQueued = false
  let jobRefreshTimer: number | null = null

  if (getCurrentScope())
    onScopeDispose(() => {
      disposed = true
      disconnect()
    })

  async function refreshJobs() {
    if (disposed) return
    if (jobRequest) {
      // Coalesce bursts of SSE events: at most one request is in flight and
      // one rerun is queued after it settles.
      jobRefreshQueued = true
      return jobRequest
    }
    const controller = new AbortController()
    jobController = controller
    let request: Promise<void> | null = null
    request = (async () => {
      try {
        const result = await api.jobs(controller.signal)
        if (!disposed && !controller.signal.aborted) jobs.value = result.items
      } catch (caught) {
        if (disposed || controller.signal.aborted || isAbortError(caught)) return
        error.value = caught instanceof Error ? caught.message : 'Unable to load jobs'
      } finally {
        if (jobController === controller) jobController = null
        if (jobRequest === request) jobRequest = null
        if (jobRefreshQueued && !disposed) {
          jobRefreshQueued = false
          void refreshJobs()
        }
      }
    })()
    jobRequest = request
    return request
  }

  function scheduleJobsRefresh() {
    if (disposed || jobRefreshTimer !== null) return
    // Debounce the event flood; an in-flight request adds only one rerun.
    jobRefreshTimer = window.setTimeout(() => {
      jobRefreshTimer = null
      void refreshJobs()
    }, 150)
  }

  async function refreshAll() {
    if (disposed) return
    allController?.abort()
    const controller = new AbortController()
    allController = controller
    isLoading.value = true
    error.value = null
    try {
      const [jobResult, auditResult, statusResult] = await Promise.all([
        api.jobs(controller.signal), api.auditEntries(controller.signal), api.operationsStatus(controller.signal),
      ])
      if (disposed || controller.signal.aborted) return
      jobs.value = jobResult.items
      audits.value = auditResult.items
      status.value = statusResult
    } catch (caught) {
      if (disposed || controller.signal.aborted || isAbortError(caught)) return
      error.value = caught instanceof Error ? caught.message : 'Unable to load operations data'
    } finally {
      if (allController === controller) {
        allController = null
        isLoading.value = false
      }
    }
  }

  function connect() {
    disconnect()
    if (disposed) return
    streamState.value = 'connecting'
    events = new EventSource('/api/v1/jobs/events')
    events.onopen = () => { streamState.value = 'connected' }
    events.onerror = () => { streamState.value = 'reconnecting' }
    events.addEventListener('job', scheduleJobsRefresh)
    refreshTimer = window.setInterval(() => { void refreshJobs() }, 15_000)
  }

  function disconnect() {
    events?.close()
    events = null
    if (refreshTimer !== null) window.clearInterval(refreshTimer)
    refreshTimer = null
    if (jobRefreshTimer !== null) window.clearTimeout(jobRefreshTimer)
    jobRefreshTimer = null
    jobRefreshQueued = false
    jobController?.abort()
    jobController = null
    allController?.abort()
    allController = null
    isLoading.value = false
  }

  async function cancel(id: number) {
    await api.cancelJob(csrfToken(), id)
    await refreshJobs()
  }

  async function retry(id: number) {
    await api.retryJob(csrfToken(), id)
    await refreshJobs()
  }

  async function testConnection(target: api.ConnectionTest['target']) {
    testingTarget.value = target
    try { await api.testConnection(csrfToken(), target); status.value = await api.operationsStatus() }
    finally { testingTarget.value = null }
  }

  return { jobs, audits, status, error, isLoading, streamState, testingTarget, refreshAll, refreshJobs, connect, disconnect, cancel, retry, testConnection }
}
