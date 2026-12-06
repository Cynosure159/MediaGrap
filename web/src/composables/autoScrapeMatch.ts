import type { Candidate } from '@/api/types'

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
