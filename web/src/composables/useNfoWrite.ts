import { shallowRef } from 'vue'
import { RequestError } from '@/api/client'
import { applyNfo, type MediaItem, type TVShow, type NfoResult, type NfoWriteOutcome } from '@/api/library'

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

export interface NfoReport {
  item: MediaItem | TVShow
  title: string
  outcome: NfoWriteOutcome
}

export type ReportWrite = (report: NfoReport, current: boolean) => void

export function nfoComplete(outcome: NfoWriteOutcome) {
  return outcome.nfoWritten && !outcome.auditFailed && !outcome.results?.some(row => row.state !== 'applied')
}

// A retry replaces only one persisted plan's result. Keep every sibling,
// including files that need a manual check.
export async function retryNfoFile(csrf: string, previous: NfoWriteOutcome, item: NfoResult) {
  if (!previous?.results?.includes(item) || !canRetryNfo(item)) return null
  let result: NfoResult
  let auditFailed = previous.auditFailed
  try {
    const plan = await applyNfo(csrf, item.planId)
    result = { ...item, state: plan.state, nfoWritten: plan.nfoWritten, retryable: false }
  } catch (error) {
    const write = error instanceof RequestError ? error.write : undefined
    auditFailed ||= write?.auditFailed
    result = write?.results?.find(row => row.planId === item.planId)
      ?? { ...item, state: error instanceof RequestError && error.code === 'nfo_stale' ? 'conflicted' : 'needs_review', retryable: false }
  }
  const results = previous.results.map(row => row === item ? result : row)
  if (results.every(row => row.state === 'applied')) auditFailed = false
  return { ...previous, auditFailed, results, nfoWritten: results.every(row => row.nfoWritten) }
}

export function useNfoWrite(csrf: () => string, reportWrite?: ReportWrite) {
  const outcome = shallowRef<NfoWriteOutcome | null>(null)

  // Capture the workspace callback at setup. A keyed inspector can be gone
  // before a committed operation returns, so its events are no longer delivered.
  function report(target: Omit<NfoReport, 'outcome'>, result: NfoWriteOutcome, current: boolean) {
    if (reportWrite) reportWrite({ ...target, outcome: result }, current)
    else if (current) outcome.value = result
  }

  async function retryFile(item: NfoResult) {
    const previous = outcome.value
    if (!previous) return false
    const result = await retryNfoFile(csrf(), previous, item)
    if (!result || outcome.value !== previous) return false
    outcome.value = result
    return true
  }

  return { outcome, report, retryFile }
}
