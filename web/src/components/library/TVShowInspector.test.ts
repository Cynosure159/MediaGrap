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
import { heroButton, labels } from './test/inspectorControls'
import TVOverviewTab from './inspector/TVOverviewTab.vue'
import TVArtworkTab from './inspector/TVArtworkTab.vue'
import TVSeasonJobPanel from './inspector/TVSeasonJobPanel.vue'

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
    wrapper = mount(TVShowInspector, { attachTo: document.body, props: { selection: { kind: 'season', showId: 1, seasonNumber: 0 }, csrfToken: 'csrf', scanRevision: 0, labels } })
    await flushPromises()
  }
  it('opens the season job controls without enqueuing and drills into the chosen episode', async () => {
    await open()
    const toggle = wrapper.get('[aria-controls="season-jobs"]')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    expect(wrapper.get('#season-jobs').isVisible()).toBe(false)
    await toggle.trigger('click')
    expect(wrapper.get('#season-jobs').isVisible()).toBe(true)
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
    await wrapper.get('.ep-title-main').trigger('click')
    expect(wrapper.emitted('selectEpisode')).toEqual([[{ kind: 'episode', showId: 1, seasonNumber: 0, episodeId: 3 }]])
  })

  it('keeps the hero, sticky tabs and season controls when the route changes tabs', async () => {
    await open()
    const hero = wrapper.get('.inspector-hero').element
    const tabs = wrapper.get('.workshop-tabs').element
    await wrapper.get('[aria-controls="season-jobs"]').trigger('click')
    for (const activeTab of ['artwork', 'cast', 'nfo', 'files', 'overview'] as const) {
      await wrapper.setProps({ activeTab, selection: { kind: 'season', seasonNumber: 0, showId: 1 } })
      expect(wrapper.get('.inspector-hero').element).toBe(hero)
      expect(wrapper.get('.workshop-tabs').element).toBe(tabs)
      expect(wrapper.get('.workshop-tabs').findAll('button')).toHaveLength(5)
      expect(wrapper.get('[aria-controls="season-jobs"]').attributes('aria-expanded')).toBe('true')
    }
  })

  it('toggles the temporary marker and returns to the catalog from the Hero', async () => {
    await open()
    const marker = heroButton(wrapper, labels.temporaryMetadataMarker)
    expect(marker.attributes('title')).toBe(labels.temporaryMetadataMarkerHelp)
    expect(marker.attributes('aria-pressed')).toBe('false')
    await marker.trigger('click')
    expect(marker.attributes('aria-pressed')).toBe('true')
    await wrapper.get('.tv-back').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })

  it('keeps the draft and offers retry and cancel in the Hero after a save failure', async () => {
    const save = vi.spyOn(api, 'previewTVNfoPlans').mockRejectedValue(new Error('Save failed'))
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Unsaved title')
    await heroButton(wrapper, labels.save).trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledExactlyOnceWith('csrf', 1)
    expect(wrapper.text()).toContain('Save failed')
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Unsaved title')
    expect(heroButton(wrapper, labels.save).element.disabled).toBe(false)
    expect(wrapper.get('.mobile-save-bar .btn-primary').text()).toBe(labels.save)
    await heroButton(wrapper, labels.cancel).trigger('click')
    expect(wrapper.find('.mobile-save-bar').exists()).toBe(false)
    expect(wrapper.getComponent(TVOverviewTab).props('draft').title).toBe('Saved show')
  })

  it('blocks background writes for a bookmarked season absent from initial details', async () => {
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, episodes: [] })
    await open()
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canStart')).toBe(false)
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
  })
  it('retains the synchronous season action separately from explicit background writes', async () => {
    await open()
    await heroButton(wrapper, labels.scrape).trigger('click'); await flushPromises()
    expect(api.scrapeTVSeason).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0)
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    expect(api.enqueueTVSeasonJob).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0)
  })
  it.each(['missing', 'uncertain'] as const)('preserves dirty drafts on terminal refresh and gates %s targets', async state => {
    await open()
    await heroButton(wrapper, labels.edit).trigger('click'); await flushPromises()
    const draft = wrapper.findComponent(TVOverviewTab).props('draft')
    draft.title = 'Unsaved title'
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    vi.mocked(api.tvSeasonJobs).mockResolvedValue({ items: [{ ...running, job: { ...running.job, state: 'failed' } }] })
    vi.mocked(api.tvSeasonJob).mockResolvedValue({ ...running, job: { ...running.job, state: 'failed' }, retryEligible: true })
    vi.mocked(api.tvShowDetail).mockRejectedValue(new RequestError('unavailable', state === 'missing' ? 404 : 503))
    await vi.advanceTimersByTimeAsync(2000); await flushPromises()
    expect(wrapper.findComponent(TVOverviewTab).props('draft').title).toBe('Unsaved title')
    expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true)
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

  it('shows a localized heading and a show-level Logo status, with the image in Artwork', async () => {
    const showWithLogo: api.TVShowDetail = {
      ...structuredClone(detail),
      artwork: [{ id: 'art-10', relativePath: 'Synthetic/clearlogo.png', kind: 'image' }],
      metadata: { ...detail.metadata, title: '绝命毒师', originalTitle: 'Breaking Bad' },
    }
    vi.mocked(api.tvShowDetail).mockResolvedValue(showWithLogo)
    wrapper = mount(TVShowInspector, {
      attachTo: document.body,
      props: { selection: { kind: 'show', showId: 1 }, csrfToken: 'csrf', scanRevision: 0, labels },
    })
    await flushPromises()

    expect(wrapper.get('.inspector-hero h1.main-title').text()).toBe('绝命毒师')
    expect(wrapper.find('.hero-clearlogo').exists()).toBe(false)
    expect(wrapper.get('.inspector-hero p.sub-title').text()).toBe('Breaking Bad')

    const logoStatus = wrapper.findAll('.hero-health-item').find(node => node.text().includes(labels.logo))
    expect(logoStatus).toBeDefined()
    expect(logoStatus!.get('.dot').classes()).toContain('dot-ok')

    await wrapper.setProps({ activeTab: 'artwork' })
    expect(wrapper.getComponent(TVArtworkTab).props('logoUrl')).toBe(api.tvArtworkUrl(1, 'art-10'))

    await wrapper.setProps({ selection: { kind: 'season', showId: 1, seasonNumber: 0 }, activeTab: 'overview' })
    await flushPromises()
    expect(wrapper.findAll('.hero-health-item').find(node => node.text().includes(labels.logo))).toBeUndefined()
  })

  it('ignores clearart and season logos for the show, and hides duplicate titles', async () => {
    vi.mocked(api.tvShowDetail).mockResolvedValue({
      ...structuredClone(detail),
      artwork: [
        { id: 'art-11', relativePath: 'Synthetic/clearart.png', kind: 'image' },
        { id: 'art-12', relativePath: 'Synthetic/Season 1/clearlogo.png', kind: 'image' },
      ],
      metadata: { ...detail.metadata, title: 'Breaking Bad', originalTitle: 'Breaking Bad' },
    })
    wrapper = mount(TVShowInspector, {
      attachTo: document.body,
      props: { selection: { kind: 'show', showId: 1 }, csrfToken: 'csrf', scanRevision: 0, labels },
    })
    await flushPromises()

    expect(wrapper.get('.inspector-hero h1.main-title').text()).toBe('Breaking Bad')
    expect(wrapper.find('.inspector-hero .sub-title').exists()).toBe(false)
    const logoAfterClearart = wrapper.findAll('.hero-health-item').find(node => node.text().includes(labels.logo))
    expect(logoAfterClearart!.get('.dot').classes()).toContain('dot-warn')

    await wrapper.setProps({ activeTab: 'artwork' })
    expect(wrapper.getComponent(TVArtworkTab).props('logoUrl')).toBe('')
  })
})
