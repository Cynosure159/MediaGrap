import * as api from '@/api/library'
import type { TVShowDetail } from '@/api/library'

type PendingDetail = {
  promise: Promise<TVShowDetail>
  owners: Set<string>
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
  let entry = existing && !existing.owners.has(owner) ? existing : undefined
  if (!entry) {
    const shared = signal ? api.tvShowDetail(id, signal) : api.tvShowDetail(id)
    entry = { promise: shared, owners: new Set([owner]) }
    pending.set(id, entry)
    shared.then(
      () => { if (pending.get(id)?.promise === shared) pending.delete(id) },
      () => { if (pending.get(id)?.promise === shared) pending.delete(id) },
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
