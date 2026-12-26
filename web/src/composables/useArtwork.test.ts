import { afterEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { useArtwork } from './useArtwork'

vi.mock('@/api/library', () => ({
  artworkCandidates: vi.fn(),
  scrapeArtworkCandidates: vi.fn(),
  previewArtworkSelection: vi.fn(),
  applyArtwork: vi.fn(),
  getArtworkPlan: vi.fn(),
}))

const candidate = (id: string, kind: 'poster' | 'fanart'): api.ArtworkCandidate => ({
  id,
  mediaItemId: 21,
  provider: 'fanart.tv',
  providerAssetId: id,
  kind,
  sourceUrl: `https://assets.fanart.tv/fanart/${id}.jpg`,
  previewUrl: `https://assets.fanart.tv/preview/${id}.jpg`,
  language: 'en',
  likes: 1,
  width: 100,
  height: 100,
  mimeType: 'image/jpeg',
})

describe('useArtwork', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.clearAllMocks()
  })

  it('selects the first candidate only for artwork kinds without local files', async () => {
    vi.mocked(api.scrapeArtworkCandidates).mockResolvedValueOnce({ items: [candidate('poster-1', 'poster'), candidate('fanart-1', 'fanart')] })
    const artwork = useArtwork(() => 21, () => 'csrf', kind => kind === 'poster')

    await artwork.scrape()

    expect(artwork.selected.poster).toBeFalsy()
    expect(artwork.selected.fanart).toBe('fanart-1')
  })

  it('aborts and ignores an in-flight plan poll after closing', async () => {
    vi.useFakeTimers()
    const pendingPlan = {
      id: 'art-plan-1',
      mediaItemId: 21,
      state: 'previewed',
      createdAt: '2026-09-01T00:00:00Z',
      assets: [],
    } satisfies api.ArtworkPlan
    const queuedPlan = { ...pendingPlan, state: 'queued' }
    let resolvePoll: (plan: api.ArtworkPlan) => void = () => undefined
    vi.mocked(api.previewArtworkSelection).mockResolvedValueOnce(pendingPlan)
    vi.mocked(api.applyArtwork).mockResolvedValueOnce(queuedPlan)
    vi.mocked(api.getArtworkPlan).mockImplementationOnce(() => new Promise(resolve => { resolvePoll = resolve }))
    const artwork = useArtwork(() => 21, () => 'csrf')
    artwork.selected.poster = 'poster-1'

    await artwork.preview()
    await artwork.apply()
    await vi.advanceTimersByTimeAsync(800)
    const signal = vi.mocked(api.getArtworkPlan).mock.calls[0]?.[1]
    artwork.closePlan()
    resolvePoll({ ...queuedPlan, state: 'applied' })
    await Promise.resolve()

    expect(signal?.aborted).toBe(true)
    expect(artwork.plan.value).toBeNull()
  })
})
