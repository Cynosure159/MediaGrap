import * as api from '@/api/library'
import type { TVShowDetail } from '@/api/library'

type PendingDetail = {
  promise: Promise<TVShowDetail>
  owners: Set<string>
  cancelled: boolean
  cleanup: () => void
}

const pending = new Map<number, PendingDetail>()

function abortError() {
  return new DOMException('The operation was aborted', 'AbortError')
}

export function requestTVShowDetail(id: number, signal?: AbortSignal, owner = 'default'): Promise<TVShowDetail> {
  if (signal?.aborted) return Promise.reject(abortError())

  const existing = pending.get(id)
  // The catalog and inspector can share one request, while each consumer may
  // supersede its own stale request when the selection changes.
  let entry = existing && !existing.cancelled && !existing.owners.has(owner) ? existing : undefined
  if (!entry) {
    const requestController = signal ? new AbortController() : undefined
    const shared = requestController
      ? api.tvShowDetail(id, requestController.signal)
      : api.tvShowDetail(id)
    const created: PendingDetail = { promise: shared, owners: new Set([owner]), cancelled: false, cleanup: () => {} }
    if (signal && requestController) {
      const cancel = () => {
        if (created.owners.has('catalog')) return
        created.cancelled = true
        requestController.abort()
      }
      signal.addEventListener('abort', cancel, { once: true })
      created.cleanup = () => signal.removeEventListener('abort', cancel)
    }
    pending.set(id, created)
    entry = created
    shared.then(
      () => {
        created.cleanup()
        if (pending.get(id)?.promise === shared) pending.delete(id)
      },
      () => {
        created.cleanup()
        if (pending.get(id)?.promise === shared) pending.delete(id)
      },
    )
  } else {
    entry.owners.add(owner)
  }

  const shared = entry.promise
  if (!signal) return shared
  return new Promise<TVShowDetail>((resolve, reject) => {
    const abort = () => {
      signal.removeEventListener('abort', abort)
      reject(abortError())
    }
    signal.addEventListener('abort', abort, { once: true })
    shared.then(
      value => {
        signal.removeEventListener('abort', abort)
        if (!signal.aborted) resolve(value)
      },
      error => {
        signal.removeEventListener('abort', abort)
        if (!signal.aborted) reject(error)
      },
    )
  })
}
