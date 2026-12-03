import { describe, expect, it } from 'vitest'
import type { TVEpisode, TVEpisodeMetadata } from '@/api/types'
import { findMissingAiredEpisodes } from './tvMissingEpisodes'

const makeLocal = (seasonNumber: number, episodeStart: number, episodeEnd = episodeStart): TVEpisode => ({
  id: seasonNumber * 100 + episodeStart,
  sourceId: 1,
  relativePath: `Show/Season ${seasonNumber}/S0${seasonNumber}E0${episodeStart}.mkv`,
  titleHint: `Episode ${episodeStart}`,
  yearHint: 2024,
  fileSize: 100,
  modifiedAt: '',
  sidecars: [],
  seasonNumber,
  episodeStart,
  episodeEnd,
})

const makeMeta = (seasonNumber: number, episodeNumber: number, airDate: string, title = ''): TVEpisodeMetadata => ({
  seasonNumber,
  episodeNumber,
  title: title || `Meta Ep ${episodeNumber}`,
  overview: '',
  airDate,
  runtimeMinutes: null,
  stillUrl: '',
})

describe('findMissingAiredEpisodes', () => {
  it('returns only aired episodes missing locally and respects multi-episode ranges', () => {
    const local = [
      makeLocal(1, 1, 2), // covers E01 and E02
      makeLocal(1, 4, 4), // covers E04
    ]
    const metadata = [
      makeMeta(1, 1, '2026-01-01', 'Pilot'),
      makeMeta(1, 2, '2026-01-08', 'Second'),
      makeMeta(1, 3, '2026-01-15', 'Missing Aired'),
      makeMeta(1, 4, '2026-01-22', 'Fourth'),
      makeMeta(1, 5, '2099-05-01', 'Unaired Future'),
      makeMeta(1, 6, '', 'No Air Date'),
      makeMeta(2, 1, '2026-02-01', 'Other Season'),
    ]

    const missing = findMissingAiredEpisodes(1, local, metadata, '2026-06-01')
    expect(missing).toEqual([
      {
        seasonNumber: 1,
        episodeNumber: 3,
        code: 'S01E03',
        title: 'Missing Aired',
        airDate: '2026-01-15',
      },
    ])
  })
})
