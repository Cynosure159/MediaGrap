import { afterEach, expect, it, vi } from 'vitest'
import { scrapeTVSeason, selectTVShowCandidate } from './library'

afterEach(() => vi.restoreAllMocks())

it('sends the displayed file count on show and season writes', async () => {
  const fetcher = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response('{}'))
  await selectTVShowCandidate('csrf', 42, '71', 9)
  expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/select', expect.objectContaining({
    method: 'POST', body: '{"candidateId":"71","expectedNfoCount":9}',
  }))
  await scrapeTVSeason('csrf', 42, 0, 4)
  expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/seasons/0/scrape', expect.objectContaining({
    method: 'POST', body: '{"expectedNfoCount":4}',
  }))
})
