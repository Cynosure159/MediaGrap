import { afterEach, describe, expect, it, vi } from 'vitest'
import { enqueueTVSeasonJob, retryTVSeasonJob, tvSeasonJob, tvSeasonJobs } from './library'

afterEach(() => vi.restoreAllMocks())
describe('TV season job API', () => {
  it('uses the explicit write operation and dedicated retry route with CSRF', async () => {
    const fetcher = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response('{}'))
    await enqueueTVSeasonJob('csrf', 42, 0)
    expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/seasons/0/scrape-jobs', expect.objectContaining({ method: 'POST', headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': 'csrf' }, body: '{"operation":"scrape_and_write_nfo"}' }))
    await retryTVSeasonJob('csrf', 71)
    expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/scrape-jobs/71/retry-failed', expect.objectContaining({ method: 'POST', headers: { 'X-CSRF-Token': 'csrf' } }))
  })
  it('passes cancellation signals to bounded rediscovery and exact reads', async () => {
    const fetcher = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response('{}'))
    const signal = new AbortController().signal
    await tvSeasonJobs(42, 0, signal)
    expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/seasons/0/scrape-jobs', expect.objectContaining({ signal }))
    await tvSeasonJob(71, signal)
    expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/scrape-jobs/71', expect.objectContaining({ signal }))
  })
  it('surfaces retry conflicts without generic fallback', async () => {
    const fetcher = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{"error":{"message":"conflict"}}', { status: 409 }))
    await expect(retryTVSeasonJob('csrf', 71)).rejects.toMatchObject({ status: 409 })
    expect(fetcher).toHaveBeenCalledTimes(1)
  })
})
