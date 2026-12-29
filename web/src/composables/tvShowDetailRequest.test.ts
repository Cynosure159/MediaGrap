import { afterEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { requestTVShowDetail } from './tvShowDetailRequest'

function detail(): api.TVShowDetail {
  return {
    show: { id: 1, sourceId: 1, relativePath: 'Synthetic', titleHint: 'Synthetic', yearHint: null, episodeCount: 0, seasonCount: 0 },
    episodes: [],
    artwork: [],
    writable: true,
    metadataOrigin: 'draft',
    metadata: {
      showId: 1,
      provider: '',
      providerId: '',
      title: 'Synthetic',
      originalTitle: '',
      year: null,
      overview: '',
      genres: [],
      posterUrl: '',
      backdropUrl: '',
      rating: null,
      votes: null,
      status: '',
      network: '',
      cast: [],
      episodes: [],
    },
  }
}

afterEach(() => vi.restoreAllMocks())

describe('requestTVShowDetail', () => {
  it('keeps the catalog consumer alive when the inspector cancels a shared request', async () => {
    let resolve!: (value: api.TVShowDetail) => void
    const pending = new Promise<api.TVShowDetail>(finish => { resolve = finish })
    const request = vi.spyOn(api, 'tvShowDetail').mockReturnValue(pending)
    const inspectorController = new AbortController()

    const inspector = requestTVShowDetail(1, inspectorController.signal, 'inspector')
    const catalog = requestTVShowDetail(1, undefined, 'catalog')
    expect(request).toHaveBeenCalledExactlyOnceWith(1, expect.any(AbortSignal))

    inspectorController.abort()
    await expect(inspector).rejects.toMatchObject({ name: 'AbortError' })
    const result = detail()
    resolve(result)
    await expect(catalog).resolves.toBe(result)
  })

  it('starts a fresh catalog request after a canceled inspector request', async () => {
    const request = vi.spyOn(api, 'tvShowDetail')
      .mockReturnValueOnce(new Promise<api.TVShowDetail>(() => {}))
      .mockResolvedValueOnce(detail())
    const inspectorController = new AbortController()
    const inspector = requestTVShowDetail(2, inspectorController.signal, 'inspector')
    inspectorController.abort()
    await expect(inspector).rejects.toMatchObject({ name: 'AbortError' })

    const result = await requestTVShowDetail(2, undefined, 'catalog')
    expect(request).toHaveBeenCalledTimes(2)
    expect(result.show.titleHint).toBe('Synthetic')
  })

  it('recovers a same-show inspector request after navigation cancels the previous one', async () => {
    let resolveNext!: (value: api.TVShowDetail) => void
    const request = vi.spyOn(api, 'tvShowDetail')
      .mockReturnValueOnce(new Promise<api.TVShowDetail>(() => {}))
      .mockReturnValueOnce(new Promise<api.TVShowDetail>(finish => { resolveNext = finish }))
    const firstController = new AbortController()
    const first = requestTVShowDetail(3, firstController.signal, 'inspector')
    firstController.abort()
    await expect(first).rejects.toMatchObject({ name: 'AbortError' })

    const secondController = new AbortController()
    const second = requestTVShowDetail(3, secondController.signal, 'inspector')
    const result = detail()
    resolveNext(result)
    await expect(second).resolves.toBe(result)
    expect(request).toHaveBeenCalledTimes(2)
  })
})
