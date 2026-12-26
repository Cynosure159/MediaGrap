import { shallowRef } from 'vue'
import { RequestError } from '@/api/client'
import { applyNfo, type NfoResult, type NfoWriteOutcome } from '@/api/library'

export function nfoMessage(error: unknown, labels: Record<string, string>) {
  if (error instanceof RequestError && error.code && labels[error.code]) return labels[error.code]
  if (error instanceof TypeError) return labels.nfoUnknown
  return error instanceof Error ? error.message : labels.errorWriteNfo
}

// Both manual confirms and direct selections can partially succeed. Only
// a committed library change should trigger the inspector's saved-state refresh.
export async function nfoResult(operation: Promise<NfoWriteOutcome>): Promise<NfoWriteOutcome> {
  try {
    const { metadataSaved, nfoWritten, results, auditFailed } = await operation
    return { metadataSaved, nfoWritten, results, auditFailed }
  } catch (error) {
    if (error instanceof RequestError && error.write?.metadataSaved) return error.write
    throw error
  }
}

export function canRetryNfo(item: NfoResult) {
  return item.retryable && (item.state === 'failed' || item.state === 'previewed')
}

export function useNfoWrite(csrf: () => string) {
  const outcome = shallowRef<NfoWriteOutcome | null>(null)

  // A retry operates on just one persisted plan. Keep the other outcomes,
  // including any uncertain publication, until the user leaves this selection.
  async function retryFile(item: NfoResult) {
    const previous = outcome.value
    if (!previous?.results?.includes(item) || !canRetryNfo(item)) return false
    let result: NfoResult
    let auditFailed = previous.auditFailed
    try {
      const plan = await applyNfo(csrf(), item.planId)
      result = { ...item, state: plan.state, nfoWritten: plan.nfoWritten, retryable: false }
    } catch (error) {
      const write = error instanceof RequestError ? error.write : undefined
      auditFailed ||= write?.auditFailed
      result = write?.results?.find(row => row.planId === item.planId)
        ?? { ...item, state: error instanceof RequestError && error.code === 'nfo_stale' ? 'conflicted' : 'needs_review', retryable: false }
    }
    if (outcome.value !== previous) return false
    const results = previous.results.map(row => row === item ? result : row)
    if (results.every(row => row.state === 'applied')) auditFailed = false
    outcome.value = { ...previous, auditFailed, results, nfoWritten: results.every(row => row.nfoWritten) }
    return true
  }

  return { outcome, retryFile }
}
