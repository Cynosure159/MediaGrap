import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { router } from '@/router'
import TodoContextBar from './TodoContextBar.vue'
import type { ScanWorkItem } from '@/api/types'

vi.mock('@/api/library', () => ({
  scanWorkItems: vi.fn(),
  updateScanWorkItem: vi.fn(),
}))

const first: ScanWorkItem = {
  id: 11, scanId: 7, sourceId: 3, mediaItemId: 42, changeType: 'added', reasons: ['nfo_missing'],
  affectedFiles: ['Movie.mkv'], nextAction: 'write_nfo', status: 'pending', attempt: 0,
  title: 'Movie', relativePath: 'Movie/Movie.mkv', missing: false, createdAt: '', updatedAt: '',
}
const second: ScanWorkItem = {
  ...first, id: 12, mediaItemId: 43, title: 'Next movie', relativePath: 'Next/Next.mkv',
}

describe('TodoContextBar', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await router.push('/movies')
    vi.mocked(api.scanWorkItems)
      .mockResolvedValueOnce({ items: [first, second], total: 2, nextCursor: 0, summary: { actionable: 2, byReason: {}, byChangeType: {} } })
      .mockResolvedValue({ items: [second], total: 1, nextCursor: 0, summary: { actionable: 1, byReason: {}, byChangeType: {} } })
    vi.mocked(api.updateScanWorkItem).mockResolvedValue({ ...first, status: 'completed', attempt: 1 })
  })

  it('keeps the review filter while completing and opening the next item', async () => {
    const wrapper = mount(TodoContextBar, {
      props: { workItemId: 11, scanId: 7, sourceId: 3, changeType: 'added', reason: 'nfo_missing', csrfToken: 'csrf', labels: {} },
    })
    await flushPromises()
    await wrapper.get('.btn-primary').trigger('click')
    await flushPromises()

    expect(api.updateScanWorkItem).toHaveBeenCalledWith('csrf', 11, 'completed')
    expect(api.scanWorkItems).toHaveBeenLastCalledWith(
      expect.objectContaining({ scanId: 7, sourceId: 3, changeType: 'added', reason: 'nfo_missing', limit: 50, after: 0 }),
      undefined,
    )
    expect(router.currentRoute.value.name).toBe('movies')
    expect(router.currentRoute.value.query).toMatchObject({ movie: '43', todo: '12', todoScan: '7', todoSource: '3', todoReason: 'nfo_missing', todoChange: 'added' })
    await wrapper.setProps({ workItemId: 12 })
    await flushPromises()
    expect(wrapper.text()).toContain('Next movie')
  })
})
