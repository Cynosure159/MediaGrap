import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TVFileAuditTab from './TVFileAuditTab.vue'
import type { MediaInspection, TVEpisode } from '@/api/types'
import * as api from '@/api/library'
import { useLocale } from '@/composables/useLocale'

vi.mock('@/api/library', () => ({
  settings: vi.fn(async () => ({})),
  job: vi.fn(),
  getRenamePlan: vi.fn(),
  previewTVRename: vi.fn(),
  applyRenamePlan: vi.fn(),
}))

const labels = useLocale().t.value

const episodes: TVEpisode[] = [
  {
    id: 101,
    sourceId: 1,
    relativePath: 'Breaking Bad/Season 1/Breaking.Bad.S01E01.mkv',
    titleHint: 'Pilot',
    yearHint: 2008,
    fileSize: 100000,
    modifiedAt: '2026-09-01T00:00:00Z',
    seasonNumber: 1,
    episodeStart: 1,
    episodeEnd: 1,
    sidecars: [
      { relativePath: 'Breaking Bad/Season 1/Breaking.Bad.S01E01.nfo', kind: 'nfo' },
      { relativePath: 'Breaking Bad/Season 1/Breaking.Bad.S01E01.zh.srt', kind: 'subtitle' },
    ],
  },
  {
    id: 102,
    sourceId: 1,
    relativePath: 'Breaking Bad/Season 1/Breaking.Bad.S01E02.mkv',
    titleHint: 'Cat\'s in the Bag...',
    yearHint: 2008,
    fileSize: 100000,
    modifiedAt: '2026-09-01T00:00:00Z',
    seasonNumber: 1,
    episodeStart: 2,
    episodeEnd: 2,
    sidecars: [],
  },
]

const inspection: MediaInspection = {
  probeStatus: 'ready',
  cached: true,
  probedAt: '',
  format: { name: 'matroska', durationSeconds: 3000, bitRate: 5000 },
  video: [{ index: 0, codec: 'hevc', width: 1920, height: 1080, bitDepth: 10 }],
  audio: [{ index: 1, codec: 'eac3', channels: 6, channelLayout: '5.1', language: 'eng' }],
  subtitles: [],
  files: [],
}

describe('TVFileAuditTab', () => {
  it('renders TV episodes and automatically displays scope badge based on selection', () => {
    const wrapper = mount(TVFileAuditTab, {
      props: {
        showId: 1,
        episodes,
        selection: { kind: 'season', showId: 1, seasonNumber: 1 },
        inspection,
        inspectionLoading: false,
        inspectionError: null,
        labels,
      },
    })

    expect(wrapper.text()).toContain('S01E01')
    expect(wrapper.text()).toContain('S01E02')
    expect(wrapper.find('.scope-pill').text()).toContain('Season 1 · Video files 2')
  })

  it('automatically derives season scope when simulating dry run', async () => {
    const mockPlan = {
      id: 'plan-tv-1',
      tvShowId: 1,
      seasonNumber: 1,
      pattern: '${showTitle}/Season ${seasonNumber}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle}',
      state: 'previewed' as const,
      hasConflicts: false,
      warnings: [],
      createdAt: '2026-09-02T16:00:00Z',
      items: [
        {
          kind: 'video',
          currentPath: 'Breaking Bad/Season 1/Breaking.Bad.S01E01.mkv',
          plannedPath: 'Breaking Bad/Season 1/Breaking Bad - S01E01 - Pilot.mkv',
          operation: 'rename' as const,
          conflict: false,
          status: 'pending',
        },
      ],
    }

    vi.mocked(api.previewTVRename).mockResolvedValueOnce(mockPlan)

    const wrapper = mount(TVFileAuditTab, {
      props: {
        showId: 1,
        episodes,
        selection: { kind: 'season', showId: 1, seasonNumber: 1 },
        inspection,
        inspectionLoading: false,
        inspectionError: null,
        labels,
        csrfToken: 'csrf-123',
      },
    })

    await wrapper.find('.btn-primary').trigger('click')
    expect(api.previewTVRename).toHaveBeenCalledWith(
      'csrf-123',
      1,
      expect.stringContaining('${showTitle}'),
      { seasonNumber: 1 }
    )

    await flushPromises()

    expect(wrapper.text()).toContain('Breaking Bad - S01E01 - Pilot.mkv')
    expect(wrapper.find('.sticky-action-bar').exists()).toBe(true)

    // Execute rename
    const queued = { id: 5, state: 'queued', progressCurrent: 0, message: '', errorMessage: '' }
    vi.mocked(api.applyRenamePlan).mockResolvedValueOnce(queued)
    vi.mocked(api.job).mockResolvedValueOnce({ ...queued, state: 'succeeded' })
    vi.mocked(api.getRenamePlan).mockResolvedValueOnce({ ...mockPlan, state: 'applied' })
    await wrapper.find('.btn-primary').trigger('click')
    await flushPromises()
    expect(api.applyRenamePlan).toHaveBeenCalledWith('csrf-123', 'plan-tv-1')
    expect(wrapper.find('.sticky-action-bar').exists()).toBe(false)
    expect(wrapper.text()).toContain(labels.jobState_succeeded)
    wrapper.unmount()
  })

  it('automatically derives single episode scope when an episode is selected', async () => {
    vi.mocked(api.previewTVRename).mockResolvedValueOnce({
      id: 'plan-tv-ep',
      tvShowId: 1,
      pattern: '${showTitle} - S${seasonNumberPad}E${episodeNumberPad}',
      state: 'previewed' as const,
      hasConflicts: false,
      warnings: [],
      createdAt: '2026-09-02T16:00:00Z',
      items: [],
    })

    const wrapper = mount(TVFileAuditTab, {
      props: {
        showId: 1,
        episodes: [{ ...episodes[0]!, episodeEnd: 2 }],
        selection: { kind: 'episode', showId: 1, seasonNumber: 1, episodeId: 101 },
        inspection,
        inspectionLoading: false,
        inspectionError: null,
        labels,
        csrfToken: 'csrf-123',
      },
    })

    expect(wrapper.find('.scope-pill').text()).toContain('S01E01–E02')

    await wrapper.find('.btn-primary').trigger('click')
    expect(api.previewTVRename).toHaveBeenCalledWith(
      'csrf-123',
      1,
      expect.any(String),
      { episodeId: 101 }
    )
  })

  it('ignores stale dry-run results after switching selection', async () => {
    let resolveStale!: (plan: any) => void
    const stalePromise = new Promise<any>(resolve => {
      resolveStale = resolve
    })
    vi.mocked(api.previewTVRename).mockReturnValueOnce(stalePromise)

    const wrapper = mount(TVFileAuditTab, {
      props: {
        showId: 1,
        episodes,
        selection: { kind: 'season', showId: 1, seasonNumber: 1 },
        inspection,
        inspectionLoading: false,
        inspectionError: null,
        labels,
        csrfToken: 'csrf-123',
      },
    })

    await wrapper.find('.btn-primary').trigger('click')
    await wrapper.setProps({
      selection: { kind: 'episode', showId: 1, seasonNumber: 1, episodeId: 101 },
    })

    resolveStale({
      id: 'plan-stale-season',
      tvShowId: 1,
      pattern: '${showTitle}',
      state: 'previewed' as const,
      hasConflicts: false,
      warnings: [],
      createdAt: '2026-09-02T16:00:00Z',
      items: [
        {
          kind: 'video',
          currentPath: 'Breaking Bad/Season 1/Breaking.Bad.S01E01.mkv',
          plannedPath: 'Breaking Bad/Season 1/Stale Season Result.mkv',
          operation: 'rename' as const,
          conflict: false,
          status: 'pending',
        },
      ],
    })
    await Promise.resolve()
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).not.toContain('Stale Season Result.mkv')
    expect(wrapper.find('.sticky-action-bar').exists()).toBe(false)
  })

  it('changes template when preset selector changes', async () => {
    const wrapper = mount(TVFileAuditTab, {
      props: {
        showId: 1,
        episodes,
        inspection,
        inspectionLoading: false,
        inspectionError: null,
        labels,
      },
    })

    const select = wrapper.find('.preset-select')
    await select.setValue('plex')
    expect((wrapper.find('.pattern-input').element as HTMLInputElement).value).toContain('s${seasonNumberPad}e${episodeNumberPad}')
  })
})
