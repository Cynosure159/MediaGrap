import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TVShowInspector from './TVShowInspector.vue'

describe('TVShowInspector', () => {
  it('renders no selection state when selection is null', () => {
    const wrapper = mount(TVShowInspector, {
      props: {
        selection: null,
        csrfToken: 'test-token',
        labels: { selectShow: 'Select a TV show to inspect' },
      },
    })

    expect(wrapper.text()).toContain('Select a TV show to inspect')
  })
})

import * as api from '@/api/library'
import { RequestError } from '@/api/client'
import InspectorToolbar from './inspector/InspectorToolbar.vue'
import TVOverviewTab from './inspector/TVOverviewTab.vue'
import TVSeasonJobPanel from './inspector/TVSeasonJobPanel.vue'
import { useLocale } from '@/composables/useLocale'

const detail: api.TVShowDetail = {
  show: { id: 1, sourceId: 1, relativePath: 'Synthetic', titleHint: 'Saved show', yearHint: null, episodeCount: 1, seasonCount: 1 },
  episodes: [{ id: 3, sourceId: 1, titleHint: 'Episode', yearHint: null, modifiedAt: '', seasonNumber: 0, episodeStart: 1, episodeEnd: 1, relativePath: 'Synthetic/S00E01.mkv', fileSize: 1, sidecars: [] }],
  artwork: [], writable: true, metadataOrigin: 'draft',
  metadata: { showId: 1, provider: 'tmdb', providerId: '42', title: 'Saved show', originalTitle: '', year: null, overview: '', genres: [], posterUrl: '', backdropUrl: '', rating: null, votes: null, status: '', network: '', cast: [], episodes: [] },
}
const running: api.TVJobResult = {
  job: { id: 7, kind: 'tv_season_scrape', state: 'running', progressCurrent: 0, progressTotal: 2, message: '', errorMessage: '' },
  showId: 1, seasonNumber: 0, provider: 'tmdb', providerId: '42', counts: { pending: 2, running: 0, succeeded: 0, failed: 0, needs_review: 0 }, needsReview: false, retryEligible: false, targets: [],
}

describe('TVShowInspector background season jobs', () => {
  let wrapper: ReturnType<typeof mount>
  beforeEach(() => {
    vi.useFakeTimers()
    vi.spyOn(api, 'tvShowDetail').mockResolvedValue(structuredClone(detail))
    vi.spyOn(api, 'tvNfoRaw').mockResolvedValue({ exists: false, targetPath: '', content: '' })
    vi.spyOn(api, 'tvSeasonJobs').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'tvSeasonJob').mockResolvedValue(running)
    vi.spyOn(api, 'enqueueTVSeasonJob').mockResolvedValue(running)
    vi.spyOn(api, 'scrapeTVSeason').mockResolvedValue(detail.metadata)
  })
  afterEach(() => { wrapper?.unmount(); vi.useRealTimers(); vi.restoreAllMocks() })
  async function open() {
    wrapper = mount(TVShowInspector, { props: { selection: { kind: 'season', showId: 1, seasonNumber: 0 }, csrfToken: 'csrf', scanRevision: 0, labels: useLocale().t.value } })
    await flushPromises()
  }
  it('blocks background writes for a bookmarked season absent from initial details', async () => {
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, episodes: [] })
    await open()
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canStart')).toBe(false)
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
  })
  it('retains the synchronous season action separately from explicit background writes', async () => {
    await open()
    wrapper.findComponent(InspectorToolbar).vm.$emit('scrape'); await flushPromises()
    expect(api.scrapeTVSeason).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0)
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    expect(api.enqueueTVSeasonJob).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0)
  })
  it.each(['missing', 'uncertain'] as const)('preserves dirty drafts on terminal refresh and gates %s targets', async state => {
    await open()
    wrapper.findComponent(InspectorToolbar).vm.$emit('toggleEdit'); await flushPromises()
    const draft = wrapper.findComponent(TVOverviewTab).props('draft')
    draft.title = 'Unsaved title'
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [{ ...running, job: { ...running.job, state: 'failed' } }] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue({ ...running, job: { ...running.job, state: 'failed' }, retryEligible: true })
    vi.mocked(api.tvShowDetail).mockRejectedValue(new RequestError('unavailable', state === 'missing' ? 404 : 503))
    await vi.advanceTimersByTimeAsync(2000); await flushPromises()
    expect(wrapper.findComponent(TVOverviewTab).props('draft').title).toBe('Unsaved title')
    expect(wrapper.findComponent(InspectorToolbar).props('mutationsBlocked')).toBe(true)
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canRetry')).toBe(false)
    expect(wrapper.emitted('metadataSaved')).toBeTruthy()
    vi.mocked(api.tvShowDetail).mockResolvedValue(structuredClone(detail))
    await wrapper.setProps({ scanRevision: 1 }); await flushPromises()
    expect(wrapper.findComponent(TVOverviewTab).props('draft').title).toBe('Unsaved title')
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canRetry')).toBe(true)
  })
  it('refreshes a clean terminal selection without replacing synchronous candidate behavior', async () => {
    await open()
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [{ ...running, job: { ...running.job, state: 'succeeded' } }] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue({ ...running, job: { ...running.job, state: 'succeeded' } })
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, metadata: { ...detail.metadata, title: 'Refreshed show' } })
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('refresh'); await flushPromises()
    expect(wrapper.findComponent(TVOverviewTab).props('draft').title).toBe('Refreshed show')
  })
})
