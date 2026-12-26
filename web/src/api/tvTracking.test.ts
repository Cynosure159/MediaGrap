import { afterEach, expect, it, vi } from 'vitest'
import { refreshTVTracking, tvTracking } from './library'

afterEach(() => vi.restoreAllMocks())

it('keeps tracking reads read-only and sends CSRF only for explicit refresh', async () => {
  const fetcher = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response('{}'))
  await tvTracking(42)
  expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/tracking', expect.objectContaining({ credentials: 'same-origin' }))
  expect(fetcher.mock.calls[0][1]).not.toHaveProperty('method')
  await refreshTVTracking('csrf', 42)
  expect(fetcher).toHaveBeenLastCalledWith('/api/v1/tv/shows/42/tracking/refresh', expect.objectContaining({ method: 'POST', headers: { 'X-CSRF-Token': 'csrf' } }))
})
