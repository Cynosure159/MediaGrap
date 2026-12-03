import type { TVEpisode, TVEpisodeMetadata } from '@/api/types'

export interface MissingTVEpisode {
  seasonNumber: number
  episodeNumber: number
  code: string
  title: string
  airDate: string
}

const isoDay = /^\d{4}-\d{2}-\d{2}$/

export function formatSeasonEpisodeCode(seasonNumber: number, episodeNumber: number): string {
  return `S${String(seasonNumber).padStart(2, '0')}E${String(episodeNumber).padStart(2, '0')}`
}

export function localTodayISO(now = new Date()): string {
  const year = now.getFullYear()
  const month = String(now.getMonth() + 1).padStart(2, '0')
  const day = String(now.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

/**
 * Returns aired metadata episodes for a season that are not covered by any
 * locally indexed file (including multi-episode files spanning episodeStart..episodeEnd).
 * Episodes with an empty or future airDate are excluded.
 */
export function findMissingAiredEpisodes(
  seasonNumber: number,
  localEpisodes: readonly TVEpisode[],
  metadataEpisodes: readonly TVEpisodeMetadata[],
  today = localTodayISO(),
): MissingTVEpisode[] {
  const present = new Set<number>()
  for (const ep of localEpisodes) {
    if (ep.seasonNumber !== seasonNumber) continue
    const start = ep.episodeStart
    const end = Math.max(start, ep.episodeEnd)
    for (let n = start; n <= end; n++) present.add(n)
  }

  return metadataEpisodes
    .filter(
      meta =>
        meta.seasonNumber === seasonNumber &&
        meta.episodeNumber > 0 &&
        !present.has(meta.episodeNumber) &&
        isoDay.test(meta.airDate) &&
        meta.airDate <= today,
    )
    .sort((a, b) => a.episodeNumber - b.episodeNumber)
    .map(meta => ({
      seasonNumber: meta.seasonNumber,
      episodeNumber: meta.episodeNumber,
      code: formatSeasonEpisodeCode(meta.seasonNumber, meta.episodeNumber),
      title: meta.title || formatSeasonEpisodeCode(meta.seasonNumber, meta.episodeNumber),
      airDate: meta.airDate,
    }))
}
