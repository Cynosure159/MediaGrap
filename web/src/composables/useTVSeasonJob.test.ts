import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, shallowRef } from 'vue'
import { flushPromises } from '@vue/test-utils'
import * as api from '@/api/library'
import { useTVSeasonJob, type TVSeasonScope } from './useTVSeasonJob'

export function jobResult(state = 'running', id = 7): api.TVJobResult {
  return {
    job: { id, kind: 'tv_season_scrape', state, progressCurrent: 1, progressTotal: 2, message: '', errorMessage: '', retryCount: 0 },
    showId: 1, seasonNumber: 0, provider: 'tmdb', providerId: '42', retryEligible: state === 'failed', needsReview: state === 'interrupted',
    counts: { pending: 0, running: 0, succeeded: 1, failed: 1, needs_review: 0 },
    targets: [
      { id: 1, kind: 'season', mediaItemId: 3, episodeNumber: 1, targetPath: 'Show/Specials/season.nfo', status: 'succeeded', metadataSaved: false, nfoWritten: true, errorMessage: '' },
      { id: 2, kind: 'episode', mediaItemId: 3, episodeNumber: 1, targetPath: 'Show/Specials/S00E01.nfo', status: state === 'interrupted' ? 'needs_review' : 'failed', metadataSaved: true, nfoWritten: false, errorMessage: 'target_changed_after_save' },
    ],
  }
}
function deferred<T>() { let resolve!: (value: T) => void; const promise = new Promise<T>(r => { resolve = r }); return { promise, resolve } }
const scopes: ReturnType<typeof effectScope>[] = []
function setup() {
  const scope = shallowRef<TVSeasonScope | null>({ showId: 1, seasonNumber: 0 })
  const blocked = shallowRef(false)
  const terminal = vi.fn()
  const owner = effectScope(); scopes.push(owner)
  const state = owner.run(() => useTVSeasonJob(() => scope.value, () => 'csrf', () => blocked.value, terminal))!
  return { scope, blocked, terminal, state, owner }
}
describe('useTVSeasonJob', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.spyOn(api, 'tvSeasonJobs').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'tvSeasonJob').mockResolvedValue(jobResult())
  })
  afterEach(() => { scopes.splice(0).forEach(s => s.stop()); vi.useRealTimers(); vi.restoreAllMocks() })

  it('rediscovers persisted status on mount, serializes bounded polling and stops on disposal', async () => {
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [jobResult()] })
    const { state, owner } = setup(); await flushPromises()
    expect(state.result.value?.job.id).toBe(7)
    expect(state.canStart.value).toBe(false)
    await vi.advanceTimersByTimeAsync(2000)
    expect(api.tvSeasonJobs).toHaveBeenCalledTimes(2)
    expect(api.tvSeasonJob).toHaveBeenCalledTimes(2)
    owner.stop(); await vi.advanceTimersByTimeAsync(60_000)
    expect(api.tvSeasonJobs).toHaveBeenCalledTimes(2)
  })

  it('rejects late exact results after navigation and discovers the new season', async () => {
    const old = deferred<api.TVJobResult>()
    vi.mocked(api.tvSeasonJobs).mockResolvedValueOnce({ items: [jobResult()] }).mockResolvedValue({ items: [] })
    vi.mocked(api.tvSeasonJob).mockReturnValueOnce(old.promise)
    const { scope, state, terminal } = setup(); await flushPromises()
    const signal = vi.mocked(api.tvSeasonJob).mock.calls[0]![1]!
    scope.value = { showId: 2, seasonNumber: 1 }; await nextTick()
    expect(signal.aborted).toBe(true)
    old.resolve(jobResult('failed')); await flushPromises(); await vi.advanceTimersByTimeAsync(0)
    expect(state.result.value).toBeNull(); expect(terminal).not.toHaveBeenCalled()
    expect(api.tvSeasonJobs).toHaveBeenLastCalledWith(2, 1, expect.any(AbortSignal))
  })

  it('releases an obsolete enqueue busy token without applying its result to the new selection', async () => {
    const write = deferred<api.TVJobResult>()
    vi.spyOn(api, 'enqueueTVSeasonJob').mockReturnValue(write.promise)
    const { scope, state } = setup(); await flushPromises()
    const pending = state.start(); expect(state.busy.value).toBe(true)
    scope.value = { showId: 2, seasonNumber: 2 }; await nextTick()
    write.resolve(jobResult()); await pending; await flushPromises()
    expect(state.busy.value).toBe(false); expect(state.result.value).toBeNull()
    expect(state.canStart.value).toBe(true)
    expect(api.enqueueTVSeasonJob).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0)
  })

  it('uses only dedicated eligible-failed retry and preserves partial flags', async () => {
    const failed = jobResult('failed')
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [failed] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue(failed)
    const retry = vi.spyOn(api, 'retryTVSeasonJob').mockResolvedValue(jobResult('queued'))
    const generic = vi.spyOn(api, 'retryJob')
    const { state, blocked } = setup(); await flushPromises()
    expect(state.result.value?.targets[1]?.metadataSaved).toBe(true)
    blocked.value = true; await state.retry(); expect(retry).not.toHaveBeenCalled()
    blocked.value = false; await state.retry(); await flushPromises()
    expect(retry).toHaveBeenCalledExactlyOnceWith('csrf', 7); expect(generic).not.toHaveBeenCalled()
    vi.mocked(api.tvSeasonJob).mockResolvedValue({ ...failed, retryEligible: false })
    await state.refresh(); await state.retry(); expect(retry).toHaveBeenCalledTimes(1)
  })

  it('does not retry a result whose target remains in conflict', async () => {
    const conflict = jobResult('failed')
    conflict.retryEligible = false
    conflict.targets[1] = { ...conflict.targets[1]!, status: 'failed', errorMessage: 'target_changed' }
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [conflict] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue(conflict)
    const retry = vi.spyOn(api, 'retryTVSeasonJob')
    const { state } = setup(); await flushPromises()
    await state.retry()
    expect(retry).not.toHaveBeenCalled()
  })

  it('cancels cooperatively, refreshes terminal results, and never retries interrupted review targets', async () => {
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [jobResult()] })
    const cancel = vi.spyOn(api, 'cancelJob').mockResolvedValue(jobResult('cancelled').job)
    const retry = vi.spyOn(api, 'retryTVSeasonJob')
    const { state, terminal } = setup(); await flushPromises()
    vi.mocked(api.tvSeasonJob).mockResolvedValue(jobResult('interrupted'))
    await state.cancel(); await flushPromises()
    expect(cancel).toHaveBeenCalledExactlyOnceWith('csrf', 7)
    expect(state.result.value?.needsReview).toBe(true)
    expect(terminal).toHaveBeenCalled()
    await state.retry(); expect(retry).not.toHaveBeenCalled()
  })

  it('blocks writes on network uncertainty, backs off, and never replays an uncertain POST', async () => {
    vi.spyOn(api, 'enqueueTVSeasonJob').mockRejectedValue(new Error('connection lost'))
    const { state } = setup(); await flushPromises()
    vi.mocked(api.tvSeasonJobs).mockRejectedValue(new Error('offline'))
    await state.start(); await flushPromises()
    expect(state.busy.value).toBe(false); expect(state.verified.value).toBe(false)
    expect(state.mutationUncertain.value).toBe(true); expect(state.canStart.value).toBe(false)
    const count = vi.mocked(api.tvSeasonJobs).mock.calls.length
    await vi.advanceTimersByTimeAsync(29_000); expect(api.tvSeasonJobs).toHaveBeenCalledTimes(count)
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [jobResult('failed')] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue(jobResult('failed'))
    await vi.advanceTimersByTimeAsync(1000)
    expect(state.result.value?.job.state).toBe('failed')
    expect(api.enqueueTVSeasonJob).toHaveBeenCalledTimes(1)
  })
})
