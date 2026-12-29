import { afterEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { retryNfoIndex } from './useNfoWrite'

vi.mock('@/api/library', () => ({
  applyNfo: vi.fn(),
  retryNfoIndex: vi.fn(),
}))

describe('retryNfoIndex', () => {
  afterEach(() => vi.clearAllMocks())

  it('derives the top-level index state from an updated result', async () => {
    const item: api.NfoResult = {
      planId: 'nfo-plan',
      targetPath: 'movie.nfo',
      state: 'applied',
      nfoWritten: true,
      retryable: false,
      indexState: 'pending',
      indexError: 'database was unavailable',
    }
    const outcome: api.NfoWriteOutcome = {
      metadataSaved: true,
      nfoWritten: true,
      indexState: 'pending',
      indexError: 'database was unavailable',
      results: [item],
    }
    vi.mocked(api.retryNfoIndex).mockResolvedValueOnce({
      id: item.planId,
      indexState: 'updated',
      indexError: '',
    } as api.WritePlan)

    const updated = await retryNfoIndex(outcome, item, 'csrf-token')

    expect(updated?.indexState).toBe('updated')
    expect(updated?.indexError).toBeUndefined()
    expect(updated?.results?.[0].indexState).toBe('updated')
    expect(api.retryNfoIndex).toHaveBeenCalledWith('csrf-token', item.planId)
  })
})
