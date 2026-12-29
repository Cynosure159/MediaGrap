import { afterEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'
import { useTVArtwork } from './useTVArtwork'

vi.mock('@/api/library', () => ({
  tvArtworkCandidates: vi.fn(),
  scrapeTVArtworkCandidates: vi.fn(),
  previewTVArtworkSelection: vi.fn(),
  applyTVArtwork: vi.fn(),
  getTVArtworkPlan: vi.fn(),
  retryTVArtworkIndex: vi.fn(),
}))

function candidate(id: string, kind: api.TVArtworkKind, seasonNumber?: number): api.TVArtworkCandidate {
  return {
    id,
    showId: 9,
    scope: seasonNumber === undefined ? 'show' : 'season',
    seasonNumber,
    provider: 'fanart.tv',
    providerAssetId: id,
    kind,
    sourceUrl: `https://assets.fanart.tv/fanart/tv/9/${id}.jpg`,
    previewUrl: `https://assets.fanart.tv/preview/tv/9/${id}.jpg`,
    language: 'en',
    likes: 1,
    width: 1000,
    height: 1500,
    mimeType: 'image/jpeg',
  }
}

describe('useTVArtwork', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.clearAllMocks()
  })

  it('groups one season and avoids preselecting existing artwork', async () => {
    vi.mocked(api.scrapeTVArtworkCandidates).mockResolvedValueOnce({ items: [candidate('poster', 'season_poster', 1), candidate('banner', 'season_banner', 1)] })
    const artwork = useTVArtwork(() => 9, () => ({ scope: 'season', seasonNumber: 1 }), () => 'csrf', kind => kind === 'season_poster')

    await artwork.scrape()

    expect(artwork.groups.value.map(group => group.kind)).toEqual(['season_poster', 'season_banner'])
    expect(artwork.selected.season_poster).toBeFalsy()
    expect(artwork.selected.season_banner).toBe('banner')
  })

  it('aborts and ignores an in-flight plan poll after closing', async () => {
    vi.useFakeTimers()
    const previewed = {
      id: 'tv-plan-1',
      showId: 9,
      state: 'previewed',
      createdAt: '2026-09-01T00:00:00Z',
      assets: [],
    } satisfies api.TVArtworkPlan
    const queued = { ...previewed, state: 'queued' } as api.TVArtworkPlan
    let resolvePoll: (plan: api.TVArtworkPlan) => void = () => undefined
    vi.mocked(api.previewTVArtworkSelection).mockResolvedValueOnce(previewed)
    vi.mocked(api.applyTVArtwork).mockResolvedValueOnce(queued)
    vi.mocked(api.getTVArtworkPlan).mockImplementationOnce(() => new Promise(resolve => { resolvePoll = resolve }))
    const artwork = useTVArtwork(() => 9, () => ({ scope: 'show' }), () => 'csrf')
    artwork.selected.poster = 'poster-1'

    await artwork.preview()
    await artwork.apply()
    await vi.advanceTimersByTimeAsync(800)
    const signal = vi.mocked(api.getTVArtworkPlan).mock.calls[0]?.[1]
    artwork.closePlan()
    resolvePoll({ ...queued, state: 'applied' })
    await Promise.resolve()

    expect(signal?.aborted).toBe(true)
    expect(artwork.plan.value).toBeNull()
  })

  it('keeps a failed retry plan visible for a later index retry', async () => {
    const applied = {
      id: 'tv-plan-2',
      showId: 9,
      state: 'applied',
      indexState: 'pending',
      retryable: true,
      createdAt: '2026-09-01T00:00:00Z',
      assets: [],
    } satisfies api.TVArtworkPlan
    const failed = { ...applied, state: 'failed', indexError: 'target changed' }
    vi.mocked(api.retryTVArtworkIndex).mockRejectedValueOnce(new RequestError(
      'TV artwork was already written; the catalog index still needs updating',
      409,
      'index_refresh_failed',
      undefined,
      { plan: failed, retryable: true },
    ))
    const artwork = useTVArtwork(() => 9, () => ({ scope: 'show' }), () => 'csrf')
    artwork.plan.value = applied

    expect(await artwork.retryIndex()).toBe(false)
    expect(artwork.plan.value?.state).toBe('failed')
    expect(artwork.plan.value?.retryable).toBe(true)
    expect(artwork.error.value).toContain('TV artwork was already written')
  })
})
