import { shallowRef } from 'vue'
import { RequestError } from '@/api/client'
import { applyNfo, retryNfoIndex as retryNfoIndexRequest, type MediaItem, type TVShow, type NfoResult, type NfoWriteOutcome } from '@/api/library'

export function nfoMessage(error: unknown, labels: Record<string, string>) {
  if (error instanceof RequestError && error.code && labels[error.code]) return labels[error.code]
  if (error instanceof TypeError) return labels.nfoUnknown
  return error instanceof Error ? error.message : labels.errorWriteNfo
}

// Both manual confirms and direct selections can partially succeed. Only
// a committed library change should trigger the inspector's saved-state refresh.
export async function nfoResult(operation: Promise<NfoWriteOutcome>): Promise<NfoWriteOutcome> {
  try {
    return withIndexState(await operation)
  } catch (error) {
    if (error instanceof RequestError && error.write?.metadataSaved) return withIndexState(error.write)
    throw error
  }
}

function withIndexState(outcome: NfoWriteOutcome): NfoWriteOutcome {
  const results = outcome.results ?? []
  if (!results.length) return outcome
  const pending = results.some(row => row.indexState === 'pending')
  const updated = results.every(row => row.indexState === 'updated')
  if (!pending && !updated) return outcome
  return {
    ...outcome,
    indexState: pending ? 'pending' : 'updated',
    indexError: pending
      ? results.find(row => row.indexState === 'pending' && row.indexError)?.indexError || outcome.indexError
      : undefined,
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
  return outcome.nfoWritten && !outcome.auditFailed && outcome.indexState !== 'pending' && !outcome.results?.some(row => row.state !== 'applied' || row.indexState === 'pending')
}

// A retry replaces only one persisted plan's result. Keep every sibling,
// including files that need a manual check.
export async function retryNfoFile(csrf: string, previous: NfoWriteOutcome, item: NfoResult) {
  if (!previous?.results?.includes(item) || !canRetryNfo(item)) return null
  let result: NfoResult
  let auditFailed = previous.auditFailed
  try {
    const plan = await applyNfo(csrf, item.planId)
    result = { ...item, state: plan.state, nfoWritten: plan.nfoWritten, retryable: false, indexState: plan.indexState, indexError: plan.indexError }
  } catch (error) {
    const write = error instanceof RequestError ? error.write : undefined
    auditFailed ||= write?.auditFailed
    result = write?.results?.find(row => row.planId === item.planId)
      ?? { ...item, state: error instanceof RequestError && error.code === 'nfo_stale' ? 'conflicted' : 'needs_review', retryable: false }
  }
  const results = previous.results.map(row => row === item ? result : row)
  if (results.every(row => row.state === 'applied')) auditFailed = false
  return withIndexState({ ...previous, auditFailed, results, nfoWritten: results.every(row => row.nfoWritten) })
}

export async function retryNfoIndex(previous: NfoWriteOutcome, item: NfoResult, csrf: string) {
  if (!previous?.results?.includes(item) || item.indexState !== 'pending' || !item.nfoWritten) return null
  let result = item
  try {
    const plan = await retryNfoIndexRequest(csrf, item.planId)
    result = { ...item, indexState: plan.indexState, indexError: plan.indexError }
  } catch (error) {
    const write = error instanceof RequestError ? error.write : undefined
    result = write?.results?.find(row => row.planId === item.planId)
      ?? { ...item, indexState: 'pending', indexError: error instanceof Error ? error.message : undefined }
  }
  const next = {
    ...previous,
    results: previous.results.map(row => row === item ? result : row),
  }
  // The retry endpoint is authoritative for this committed index update.
  // Carry its settled state upward before deriving aggregate state so a
  // single-result movie write cannot remain stuck at the previous pending value.
  if (result.indexState === 'updated') {
    next.indexState = 'updated'
    next.indexError = undefined
  }
  return withIndexState(next)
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

  async function retryIndex(item: NfoResult) {
    const previous = outcome.value
    if (!previous) return false
    const result = await retryNfoIndex(previous, item, csrf())
    if (!result || outcome.value !== previous) return false
    outcome.value = result
    return true
  }

  return { outcome, report, retryFile, retryIndex }
}
