import { describe, expect, it } from 'vitest'
import type { Candidate } from '@/api/types'
import { pickConfidentCandidate } from './autoScrapeMatch'

const makeCandidate = (id: string, title: string, year: number | null, originalTitle = ''): Candidate => ({
  id,
  title,
  originalTitle,
  year,
  overview: '',
  posterUrl: '',
})

describe('pickConfidentCandidate', () => {
  it('returns the sole candidate when year matches or is absent', () => {
    const only = makeCandidate('1', 'Inception', 2010)
    expect(pickConfidentCandidate([only], 'Inception', 2010)).toEqual(only)
    expect(pickConfidentCandidate([only], 'Inception', null)).toEqual(only)
  })

  it('requires a matching title even when the provider returns one result', () => {
    const only = makeCandidate('1', 'Alien', 1979)
    expect(pickConfidentCandidate([only], 'Star Trek', 1979)).toBeNull()
    expect(pickConfidentCandidate([only], '', null)).toBeNull()
  })

  it('returns null for a sole candidate with a conflicting year', () => {
    const only = makeCandidate('1', 'Dune', 1984)
    expect(pickConfidentCandidate([only], 'Dune', 2021)).toBeNull()
  })

  it('picks a unique exact title and year match among multiple candidates', () => {
    const list = [
      makeCandidate('1', 'Dune', 1984),
      makeCandidate('2', 'Dune', 2021),
      makeCandidate('3', 'Dune: Part Two', 2024),
    ]
    expect(pickConfidentCandidate(list, 'Dune', 2021)?.id).toBe('2')
  })

  it('returns null when multiple candidates are ambiguous', () => {
    const list = [
      makeCandidate('1', 'Dune', 1984),
      makeCandidate('2', 'Dune', 2021),
    ]
    expect(pickConfidentCandidate(list, 'Dune', null)).toBeNull()
    expect(pickConfidentCandidate([], 'Dune', 2021)).toBeNull()
  })
})
