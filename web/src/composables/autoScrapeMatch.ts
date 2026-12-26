import type { Candidate, TVShow } from '@/api/types'

// A multi-episode video has one NFO, just as it has one catalog row.
export function showNfoCount(show: TVShow) {
  return 1 + show.seasonCount + show.episodeCount
}

export function directWriteLabel(labels: Record<string, string>, show?: TVShow) {
  if (!show) return labels.nfoDirectMovie || 'Write 1 movie NFO now'
  const count = showNfoCount(show)
  return (labels.nfoDirectShow || 'Full show · Write {count} NFOs now').replace('{count}', String(count))
}

function normalizeTitle(value: string): string {
  return value
    .toLowerCase()
    .replace(/[\p{P}\p{S}]+/gu, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * Returns a single high-confidence candidate for auto-scraping, or null when
 * ambiguous (caller should open the manual ScraperModal instead).
 */
export function pickConfidentCandidate(
  candidates: readonly Candidate[],
  titleHint: string,
  yearHint?: number | null,
): Candidate | null {
  const title = normalizeTitle(titleHint)
  if (!title) return null

  const yearTolerance = candidates.length === 1 ? 1 : 0
  const matches = candidates.filter(candidate => {
    if (yearHint && candidate.year && Math.abs(candidate.year - yearHint) > yearTolerance) return false
    return normalizeTitle(candidate.title) === title || normalizeTitle(candidate.originalTitle || '') === title
  })
  return matches.length === 1 ? matches[0]! : null
}
