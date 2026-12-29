import { computed, onScopeDispose, shallowRef, watch } from 'vue'
import { RequestError } from '@/api/client'
import * as api from '@/api/library'
import { tvScopeKey } from './useTVEditDraft'

export interface RenameOptions {
  target: api.RenameTarget
  csrfToken: string
  labels: Record<string, string>
  disabled?: boolean
  readOnly?: boolean
  scanRevision?: number
}

function tvScope(target: api.TVSelection) {
  if (target.kind === 'season') return { seasonNumber: target.seasonNumber }
  if (target.kind === 'episode') return { episodeId: target.episodeId }
  return {}
}

function matchesTarget(plan: api.RenamePlan, target: api.RenameTarget, pattern: string) {
  if (!plan.id || plan.pattern !== pattern) return false
  if (target.kind === 'movie') return plan.mediaItemId === target.mediaItemId
  const scope = tvScope(target)
  return plan.tvShowId === target.showId && plan.seasonNumber === scope.seasonNumber && plan.episodeId === scope.episodeId
}

export function useRenamePlan(options: RenameOptions, pattern: () => string) {
  const plan = shallowRef<api.RenamePlan | null>(null)
  const job = shallowRef<api.Job | null>(null)
  const error = shallowRef('')
  const previewing = shallowRef(false)
  const submitting = shallowRef(false)
  const submitted = shallowRef(false)
  const checking = shallowRef(false)
  const retryingIndex = shallowRef(false)
  const statusUnavailable = shallowRef(false)
  const active = computed(() => job.value?.state === 'queued' || job.value?.state === 'running')
  const busy = computed(() => submitting.value || active.value)
  const canExecute = computed(() => {
    const value = plan.value
    return !!value && !submitted.value && !busy.value && !previewing.value && !options.disabled && !options.readOnly &&
      value.state === 'previewed' && !value.hasConflicts && matchesTarget(value, options.target, pattern().trim()) &&
      value.items.some(row => row.operation !== 'keep') && !value.items.some(row => row.conflict)
  })

  let generation = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined

  function clear() {
    generation++
    clearTimeout(timer)
    controller?.abort()
    plan.value = null
    job.value = null
    error.value = ''
    previewing.value = false
    submitting.value = false
    submitted.value = false
    checking.value = false
    statusUnavailable.value = false
  }

  watch([() => options.target.kind === 'movie' ? 'movie:' + options.target.mediaItemId : tvScopeKey(options.target), pattern], clear, { flush: 'sync' })
  watch(() => options.scanRevision, () => {
    if (!submitted.value) clear()
  })
  onScopeDispose(clear)

  async function preview() {
    const value = pattern().trim()
    if (!value || options.disabled || busy.value || previewing.value) return
    clear()
    const request = generation
    const target = options.target
    previewing.value = true
    try {
      const result = target.kind === 'movie'
        ? await api.previewMediaRename(options.csrfToken, target.mediaItemId, value)
        : await api.previewTVRename(options.csrfToken, target.showId, value, tvScope(target))
      if (request !== generation) return
      if (!matchesTarget(result, target, value)) {
        error.value = options.labels.rename_scope_changed
        return
      }
      plan.value = result
    } catch (caught) {
      if (request === generation) error.value = caught instanceof Error ? caught.message : options.labels.renamePreviewError
    } finally {
      if (request === generation) previewing.value = false
    }
  }

  // The server can accept a move even if the job response never arrives.
  // In that case the preview ID is still sufficient to read the file results.
  async function refreshStatus() {
    if (!submitted.value || !plan.value || checking.value) return
    const request = generation
    const planId = plan.value.id
    checking.value = true
    controller = new AbortController()
    const signal = controller.signal
    try {
      const latest = job.value && await api.job(job.value.id, signal)
      if (request !== generation) return
      statusUnavailable.value = false
      if (latest?.state === 'queued' || latest?.state === 'running') {
        job.value = latest
        timer = setTimeout(refreshStatus, 1200)
        return
      }
      const final = await api.getRenamePlan(planId, signal)
      if (request !== generation) return
      plan.value = final
      job.value = latest
    } catch {
      if (request === generation) statusUnavailable.value = true
    } finally {
      if (request === generation) checking.value = false
    }
  }

  async function execute() {
    if (!canExecute.value || !plan.value) return
    const request = generation
    submitted.value = true
    submitting.value = true
    try {
      const accepted = await api.applyRenamePlan(options.csrfToken, plan.value.id)
      if (request !== generation) return
      job.value = accepted
      void refreshStatus()
    } catch (caught) {
      if (request !== generation) return
      if (caught instanceof RequestError && caught.status >= 400 && caught.status < 500 && caught.status !== 408) {
        clear()
        error.value = caught.code === 'rename_conflict' ? options.labels.rename_conflict : caught.message
      }
    } finally {
      if (request === generation) submitting.value = false
    }
  }

  async function retryIndex() {
    const current = plan.value
    if (!current || current.state !== 'applied' || current.indexState !== 'pending' || retryingIndex.value) return false
    retryingIndex.value = true
    try {
      plan.value = await api.retryRenameIndex(options.csrfToken, current.id)
      return plan.value.indexState === 'updated'
    } catch (caught) {
      error.value = caught instanceof Error ? caught.message : options.labels.renameIndexRetryError
      return false
    } finally {
      retryingIndex.value = false
    }
  }

  return { plan, job, previewing, submitting, submitted, checking, retryingIndex, busy, canExecute, error, statusUnavailable, preview, execute, retryIndex, clear, refreshStatus }
}
