import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import ScanWorkPanel from './ScanWorkPanel.vue'
import type { ScanWorkItem } from '@/api/types'

vi.mock('@/api/library', () => ({
  scanWorkItems: vi.fn(),
  scanWorkItem: vi.fn(),
  updateScanWorkItem: vi.fn(),
}))

const item: ScanWorkItem = {
  id: 11,
  scanId: 7,
  sourceId: 3,
  mediaItemId: 42,
  changeType: 'added',
  reasons: ['unmatched', 'nfo_missing'],
  affectedFiles: ['New.mkv', 'New.nfo'],
  nextAction: 'match',
  status: 'pending',
  attempt: 0,
  title: 'New',
  relativePath: 'New/New.mkv',
  missing: false,
  createdAt: '',
  updatedAt: '',
}

const page = {
  items: [item],
  total: 1,
  nextCursor: 0,
  summary: { actionable: 1, byReason: { unmatched: 1, nfo_missing: 1 }, byChangeType: { added: 1 } },
}

describe('ScanWorkPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.scanWorkItems).mockResolvedValue(page)
    vi.mocked(api.updateScanWorkItem).mockResolvedValue({ ...item, status: 'snoozed', attempt: 1 })
  })

  it('loads filtered details, shows reasons/files/next action, and opens the selected item', async () => {
    const wrapper = mount(ScanWorkPanel, {
      props: {
        scanId: 7,
        sourceId: 3,
        changeType: 'added',
        reason: 'nfo_missing',
        csrfToken: 'csrf',
        labels: {
          scanReason_unmatched: 'Unmatched',
          scanReason_nfo_missing: 'No local NFO',
          scanAction_match: 'Match metadata',
        },
      },
    })
    await flushPromises()

    expect(api.scanWorkItems).toHaveBeenCalledWith(
      expect.objectContaining({ scanId: 7, sourceId: 3, changeType: 'added', reason: 'nfo_missing', limit: 50, after: 0 }),
      expect.any(AbortSignal),
    )
    expect(wrapper.text()).toContain('No local NFO')
    expect(wrapper.text()).toContain('New.mkv · New.nfo')
    expect(wrapper.text()).toContain('Match metadata')

    await wrapper.get('.scan-work-open').trigger('click')
    expect(wrapper.emitted('open')).toEqual([[item]])

    await wrapper.get('select').setValue('updated')
    expect(wrapper.emitted('updateFilters')?.at(-1)).toEqual([{ sourceId: 3, changeType: 'updated', reason: 'nfo_missing' }])
  })

  it('loads and renders every item after the first cursor page', async () => {
    const firstPage = Array.from({ length: 50 }, (_, index) => ({ ...item, id: index + 1, title: `Item ${index + 1}` }))
    const secondPage = Array.from({ length: 51 }, (_, index) => ({ ...item, id: index + 51, title: `Item ${index + 51}` }))
    vi.mocked(api.scanWorkItems)
      .mockResolvedValueOnce({ ...page, items: firstPage, total: 101, nextCursor: 50 })
      .mockResolvedValueOnce({ ...page, items: secondPage, total: 101, nextCursor: 0 })
    const wrapper = mount(ScanWorkPanel, { props: { scanId: 7, csrfToken: 'csrf', labels: {} } })
    await flushPromises()

    expect(api.scanWorkItems).toHaveBeenNthCalledWith(1, expect.objectContaining({ limit: 50, after: 0 }), expect.any(AbortSignal))
    expect(api.scanWorkItems).toHaveBeenNthCalledWith(2, expect.objectContaining({ limit: 50, after: 50 }), expect.any(AbortSignal))
    expect(wrapper.findAll('.scan-work-row')).toHaveLength(101)
  })

  it('keeps failed and needs-review entries visible and records snooze attempts', async () => {
    const review = { ...item, id: 12, status: 'needs_review' as const, reasons: ['write_needs_review' as const] }
    const failed = { ...item, id: 13, status: 'failed' as const, reasons: ['nfo_invalid' as const] }
    vi.mocked(api.scanWorkItems).mockResolvedValue({ ...page, items: [review, failed], total: 2, summary: { ...page.summary, actionable: 2 } })
    const wrapper = mount(ScanWorkPanel, { props: { scanId: 7, csrfToken: 'csrf', labels: {} } })
    await flushPromises()

    expect(wrapper.findAll('.scan-work-row')).toHaveLength(2)
    expect(wrapper.text()).toContain('needs_review')
    expect(wrapper.text()).toContain('failed')
    await wrapper.find('.scan-work-actions .btn').trigger('click')
    await flushPromises()
    expect(api.updateScanWorkItem).toHaveBeenCalledWith('csrf', 12, 'snoozed')
  })

  it('shows missing detail without opening a media route', async () => {
    const missing = { ...item, id: 19, mediaItemId: 42, changeType: 'missing' as const, reasons: ['missing' as const], missing: true, seasonNumber: 2, nextAction: 'verify_source', relativePath: 'Lost.mkv' }
    vi.mocked(api.scanWorkItem).mockResolvedValue(missing)
    const wrapper = mount(ScanWorkPanel, {
      props: { scanId: 7, selectedItemId: 19, csrfToken: 'csrf', labels: { scanWorkMissingEyebrow: 'MISSING MEDIA' } },
    })
    await flushPromises()

    expect(api.scanWorkItem).toHaveBeenCalledWith(19, expect.any(AbortSignal))
    expect(wrapper.find('.scan-work-missing-detail').exists()).toBe(true)
    expect(wrapper.text()).toContain('Lost.mkv')
    expect(wrapper.text()).toContain('Season 2')
  })
})
