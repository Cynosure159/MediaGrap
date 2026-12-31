import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TVShowInspector from './TVShowInspector.vue'
import { showDetail as detail } from './test/inspectorFixtures'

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
import { heroButton, labels, previewPlan } from './test/inspectorControls'
import TVOverviewTab from './inspector/TVOverviewTab.vue'
import TVArtworkTab from './inspector/TVArtworkTab.vue'
import TVSeasonJobPanel from './inspector/TVSeasonJobPanel.vue'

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
    vi.spyOn(api, 'saveTVMetadata').mockResolvedValue(detail.metadata as never)
    vi.spyOn(api, 'saveTVRecordMetadata').mockResolvedValue(detail.metadata)
    vi.spyOn(api, 'previewTVNfoPlans').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'tvSeasonJobs').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'tvSeasonJob').mockResolvedValue(running)
    vi.spyOn(api, 'enqueueTVSeasonJob').mockResolvedValue(running)
    vi.spyOn(api, 'scrapeTVSeason').mockResolvedValue({ ...detail.metadata, metadataSaved: true, nfoWritten: true })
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

  it('keeps rename previews available while a source is paused for writes', async () => {
    vi.spyOn(api, 'tvShowDetail').mockResolvedValueOnce({ ...structuredClone(detail), writeBlocked: true })
    await open()
    await wrapper.setProps({ activeTab: 'files' })
    const planner = wrapper.getComponent({ name: 'RenamePlanner' })
    expect(planner.props('readOnly')).toBe(true)
    expect(planner.props('disabled')).toBe(false)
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
    const save = vi.spyOn(api, 'saveTVMetadata').mockRejectedValue(new Error('Save failed'))
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Unsaved title')
    await heroButton(wrapper, labels.saveToLibrary).trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledExactlyOnceWith('csrf', { kind: 'season', showId: 1, seasonNumber: 0, title: 'Unsaved title', overview: '' })
    expect(wrapper.text()).toContain('Save failed')
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Unsaved title')
    expect(heroButton(wrapper, labels.saveToLibrary).element.disabled).toBe(false)
    expect(wrapper.get('.mobile-save-bar .btn-primary').text()).toBe(labels.saveToLibrary)
    await heroButton(wrapper, labels.cancel).trigger('click')
    expect(wrapper.find('.mobile-save-bar').exists()).toBe(false)
    expect(wrapper.getComponent(TVOverviewTab).props('draft').title).toBe('Season 0')
  })

  it('marks a library save as pending until the response arrives', async () => {
    let finish!: (edit: api.TVEdit) => void
    const save = vi.spyOn(api, 'saveTVMetadata').mockReturnValue(new Promise(resolve => { finish = resolve }))
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Pending save')
    const saveClick = heroButton(wrapper, labels.saveToLibrary).trigger('click')
    await flushPromises()
    expect((wrapper.vm as unknown as { isDraftSavePending: () => boolean }).isDraftSavePending()).toBe(true)
    finish({ kind: 'season', showId: 1, seasonNumber: 0, title: 'Pending save', overview: '' })
    await saveClick
    await flushPromises()
    expect(save).toHaveBeenCalledOnce()
    expect((wrapper.vm as unknown as { isDraftSavePending: () => boolean }).isDraftSavePending()).toBe(false)
  })

  it('keeps scoped title and overview after closing a preview or failing to apply it', async () => {
    const edit: api.TVEdit = { kind: 'season', seasonNumber: 0, showId: 1, title: 'Specials', overview: 'One & two' }
    const plan: api.WritePlan = { ...previewPlan, id: 'season-only', tvEdit: edit, mediaItemId: 3, targetPath: 'Synthetic/season.nfo',
      content: '<season><plot>One &amp; two</plot></season>', state: 'previewed', conflict: false, willReplace: true }
    const preview = vi.spyOn(api, 'previewTVNfoPlans').mockResolvedValue({ items: [plan] })
    const save = vi.spyOn(api, 'saveTVMetadata')
    const apply = vi.spyOn(api, 'applyNfo').mockRejectedValue(new Error('Target changed'))
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    expect(wrapper.findAll('input')).toHaveLength(1)
    await wrapper.get('.edit-title-input').setValue(edit.title)
    await wrapper.get('.plot-textarea').setValue(edit.overview)
    await heroButton(wrapper, labels.previewTvNfo).trigger('click')
    await flushPromises()
    expect(preview).toHaveBeenCalledExactlyOnceWith('csrf', edit)
    expect(wrapper.get('[role=dialog]').text()).toContain('Season 0')
    expect(wrapper.get('[role=dialog] code').text()).toBe(plan.content)
    expect(wrapper.get('.target-path').text()).toBe(plan.targetPath)
    await wrapper.get('[role=dialog]').trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(apply).not.toHaveBeenCalled()
    expect(save).not.toHaveBeenCalled()
    await heroButton(wrapper, labels.previewTvNfo).trigger('click')
    await flushPromises()
    await wrapper.get('[role=dialog] .btn-primary').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledExactlyOnceWith('csrf', 'season-only')
    expect(wrapper.get('[role=alert]').text()).toBe('Target changed')
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe(edit.title)
    expect(wrapper.get<HTMLTextAreaElement>('.plot-textarea').element.value).toBe(edit.overview)
    expect(wrapper.emitted('metadataSaved')).toBeUndefined()
  })

  it('drops a late preview and restores each draft only on its own selection', async () => {
    const edit: api.TVEdit = { kind: 'season', showId: 1, seasonNumber: 0, title: 'Pending season', overview: '' }
    const plan: api.WritePlan = { ...previewPlan, id: 'old', mediaItemId: 3, tvEdit: edit, targetPath: 'season.nfo', content: 'old preview',
      state: 'previewed', conflict: false, willReplace: false }
    let finish!: (result: { items: api.WritePlan[] }) => void
    vi.spyOn(api, 'previewTVNfoPlans').mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    const apply = vi.spyOn(api, 'applyNfo')
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue(edit.title)
    await heroButton(wrapper, labels.previewTvNfo).trigger('click')
    await wrapper.setProps({ selection: { kind: 'show', showId: 1 } })
    finish({ items: [plan] })
    await flushPromises()
    expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Saved show')
    await wrapper.get('.edit-title-input').setValue('Pending show')
    await wrapper.setProps({ selection: { kind: 'season', showId: 1, seasonNumber: 0 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe(edit.title)
    expect(apply).not.toHaveBeenCalled()
  })

  it('blocks apply when an availability refresh loses the selected target', async () => {
    const edit: api.TVEdit = { kind: 'season', showId: 1, seasonNumber: 0, title: 'Season 0', overview: '' }
    vi.spyOn(api, 'previewTVNfoPlans').mockResolvedValue({ items: [{
      ...previewPlan, id: 'unverified', mediaItemId: 3, tvEdit: edit, targetPath: 'season.nfo', content: '<season/>',
      state: 'previewed', conflict: false, willReplace: false,
    }] })
    const apply = vi.spyOn(api, 'applyNfo')
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await heroButton(wrapper, labels.previewTvNfo).trigger('click')
    await flushPromises()
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, episodes: [] })
    await wrapper.setProps({ scanRevision: 1 })
    await flushPromises()
    expect(wrapper.get<HTMLButtonElement>('[role=dialog] .btn-primary').element.disabled).toBe(true)
    await wrapper.get('[role=dialog] .btn-primary').trigger('click')
    expect(apply).not.toHaveBeenCalled()
  })

  it('initializes the next scope from fresh details and preserves only edited fields when returning', async () => {
    const episode = { kind: 'episode', showId: 1, seasonNumber: 0, episodeId: 3 }
    const updated = structuredClone(detail)
    updated.metadata.episodes.push({ seasonNumber: 0, episodeNumber: 1, title: 'Fresh episode', overview: 'Updated by job', airDate: '', runtimeMinutes: null, stillUrl: '' })
    updated.metadata.seasons = [{ seasonNumber: 0, title: 'Specials', overview: 'Updated season' }]
    const save = vi.spyOn(api, 'saveTVMetadata').mockRejectedValue(new Error('Retry later'))
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Unsaved season')
    let finish!: (result: api.TVShowDetail) => void
    vi.mocked(api.tvShowDetail).mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue(updated)
    await wrapper.setProps({ selection: episode })
    expect(heroButton(wrapper, labels.saveToLibrary).element.disabled).toBe(true)
    expect(heroButton(wrapper, labels.previewTvNfo).element.disabled).toBe(true)
    finish(updated)
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Fresh episode')
    await wrapper.get('.edit-title-input').setValue('Title only')
    await heroButton(wrapper, labels.saveToLibrary).trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledExactlyOnceWith('csrf', { ...episode, title: 'Title only', overview: 'Updated by job' })
    await wrapper.setProps({ selection: { kind: 'season', showId: 1, seasonNumber: 0 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Unsaved season')
    expect(wrapper.get<HTMLTextAreaElement>('.plot-textarea').element.value).toBe('Updated season')
  })

  it('warns only for the affected sidecar and leaves other scopes editable', async () => {
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, nfoWarnings: [{ kind: 'season', seasonNumber: 0, mediaItemId: 3 }] })
    await open()
    expect(wrapper.text()).toContain(labels.tvNfoUnreadable)
    await heroButton(wrapper, labels.edit).trigger('click')
    expect(heroButton(wrapper, labels.previewTvNfo).element.disabled).toBe(true)
    await wrapper.setProps({ selection: { kind: 'show', showId: 1 } })
    await flushPromises()
    expect(wrapper.text()).not.toContain(labels.tvNfoUnreadable)
    expect(heroButton(wrapper, labels.previewTvNfo).element.disabled).toBe(false)
  })

  it('keeps library saves available when a scan finds a shared season.nfo', async () => {
    const save = vi.spyOn(api, 'saveTVMetadata').mockImplementation(async (_, edit) => edit)
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Local season')
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, sharedSeasonNumbers: [0, 1] })
    await wrapper.setProps({ scanRevision: 1 })
    await flushPromises()
    expect(wrapper.text()).toContain(labels.tvSharedSeasonNfo)
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canStart')).toBe(false)
    expect(heroButton(wrapper, labels.scrape).element.disabled).toBe(true)
    expect(heroButton(wrapper, labels.previewTvNfo).element.disabled).toBe(true)
    expect(heroButton(wrapper, labels.saveToLibrary).element.disabled).toBe(false)
    await heroButton(wrapper, labels.saveToLibrary).trigger('click')
    await flushPromises()
    expect(save).toHaveBeenCalledExactlyOnceWith('csrf', { kind: 'season', seasonNumber: 0, showId: 1, title: 'Local season', overview: '' })
    await wrapper.setProps({ selection: { kind: 'show', showId: 1 } })
    await flushPromises()
    expect(wrapper.text()).not.toContain(labels.tvSharedSeasonNfo)
    await heroButton(wrapper, labels.edit).trigger('click')
    expect(heroButton(wrapper, labels.previewTvNfo).element.disabled).toBe(false)
  })

  it('keeps a draft visibly in edit mode only on its own show after switching shows', async () => {
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    await wrapper.get('.edit-title-input').setValue('Unpublished season')
    const other = structuredClone(detail)
    other.show.id = 2
    other.metadata.showId = 2
    other.metadata.title = 'Other show'
    vi.mocked(api.tvShowDetail).mockResolvedValueOnce(other)
    await wrapper.setProps({ selection: { kind: 'show', showId: 2 } })
    await flushPromises()
    expect(wrapper.get('h1.main-title').text()).toBe('Other show')
    expect(wrapper.find('.edit-title-input').exists()).toBe(false)
    await wrapper.setProps({ selection: { kind: 'season', showId: 1, seasonNumber: 0 } })
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('.edit-title-input').element.value).toBe('Unpublished season')
  })

  it('submits TV field locks with the metadata save', async () => {
    await open()
    await heroButton(wrapper, labels.edit).trigger('click')
    const lock = wrapper.findAll('button').find(button => button.attributes('aria-label')?.startsWith(labels.movieFieldLock))
    expect(lock).toBeDefined()
    await lock!.trigger('click')
    const draft = wrapper.getComponent(TVOverviewTab).props('draft')
    expect(draft.lockedFields.length).toBe(1)
    const expectedLocks = [...draft.lockedFields]
    await heroButton(wrapper, labels.saveToLibrary).trigger('click')
    await flushPromises()
    expect(api.saveTVRecordMetadata).toHaveBeenCalled()
    expect(vi.mocked(api.saveTVRecordMetadata).mock.calls.at(-1)?.[2].lockedFields).toEqual(expectedLocks)
  })

  it('blocks background writes for a bookmarked season absent from initial details', async () => {
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, episodes: [] })
    await open()
    expect(wrapper.findComponent(TVSeasonJobPanel).props('canStart')).toBe(false)
    wrapper.findComponent(TVSeasonJobPanel).vm.$emit('start'); await flushPromises()
    expect(api.enqueueTVSeasonJob).not.toHaveBeenCalled()
  })
  it('keeps audit warnings and retries only the failed file after a partial season scrape', async () => {
    const failed = { planId: 'retry', targetPath: 'S00E01.nfo', state: 'failed', retryable: true, nfoWritten: false }
    const review = { planId: 'uncertain', targetPath: 'season.nfo', state: 'needs_review', retryable: false, nfoWritten: true }
    vi.mocked(api.scrapeTVSeason).mockRejectedValueOnce(new RequestError('Partial', 500, 'nfo_needs_review', {
      metadataSaved: true, nfoWritten: false, auditFailed: true, results: [failed, review],
    }))
    const apply = vi.spyOn(api, 'applyNfo').mockResolvedValue({ ...previewPlan, id: 'retry', state: 'applied', metadataSaved: true, nfoWritten: true })
    await open()
    await heroButton(wrapper, labels.scrape).trigger('click')
    await flushPromises()
    expect(wrapper.emitted('metadataSaved')).toHaveLength(1)
    expect(wrapper.get('.write-status').text()).toContain(labels.nfoLibrarySaved)
    expect(wrapper.get('.write-status').text()).toContain('S00E01.nfo')
    expect(wrapper.findAll('.write-status .btn-outline')).toHaveLength(1)
    await wrapper.get('.write-status .btn-outline').trigger('click')
    await flushPromises()
    expect(apply).toHaveBeenCalledExactlyOnceWith('csrf', 'retry')
    expect(api.scrapeTVSeason).toHaveBeenCalledTimes(1)
    const status = wrapper.get('.write-status').text()
    expect(status).toContain(labels.nfo_audit_failed)
    expect(status).toContain(labels.nfo_needs_review)
    expect(status).toContain('season.nfo')
    expect(status).toContain('S00E01.nfo')
    expect(status).toContain(labels.nfoWritten)
    expect(status).not.toContain(labels.nfoRetryWrite)
    await wrapper.setProps({ selection: { kind: 'show', showId: 1 } })
    expect(wrapper.find('.write-status').exists()).toBe(false)
  })

  it('shows provider errors without offering a file retry or reporting a library change', async () => {
    vi.mocked(api.scrapeTVSeason).mockRejectedValueOnce(new RequestError('Upstream', 502, 'provider_unavailable'))
    await open()
    await heroButton(wrapper, labels.scrape).trigger('click')
    await flushPromises()
    expect(wrapper.get('.inspector-error').text()).toBe(labels.provider_unavailable)
    expect(wrapper.find('.write-status').exists()).toBe(false)
    expect(wrapper.emitted('metadataSaved')).toBeUndefined()
  })

  it('reloads counts after a scope conflict without repeating the season write', async () => {
    await open()
    vi.mocked(api.scrapeTVSeason).mockRejectedValueOnce(new RequestError('Changed', 409, 'nfo_scope_changed'))
    const extra = { ...detail.episodes[0]!, id: 4, episodeStart: 2, episodeEnd: 2, relativePath: 'Synthetic/S00E02.mkv' }
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, episodes: [...detail.episodes, extra] })
    await heroButton(wrapper, labels.scrape).trigger('click')
    await flushPromises()
    expect(api.scrapeTVSeason).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0, 2)
    expect(wrapper.get('.inspector-error').text()).toBe(labels.nfo_scope_changed)
    expect(heroButton(wrapper, labels.scrape).text()).toContain(labels.nfoDirectSeason.replace('{count}', '3'))
    expect(wrapper.emitted('metadataSaved')).toBeUndefined()
  })

  it('updates the file count in an open show picker during a scan', async () => {
    vi.spyOn(api, 'tvShowCandidates').mockResolvedValue({ items: [{ id: '42', title: 'Synthetic', originalTitle: '', overview: '', posterUrl: '', year: null }] })
    const select = vi.spyOn(api, 'selectTVShowCandidate').mockResolvedValue({ ...detail.metadata, metadataSaved: true, nfoWritten: true })
    wrapper = mount(TVShowInspector, { props: { selection: { kind: 'show', showId: 1 }, csrfToken: 'csrf', scanRevision: 0, labels }, global: { stubs: { teleport: true } } })
    await flushPromises()
    await heroButton(wrapper, labels.scrape).trigger('click')
    await flushPromises()
    const choice = () => wrapper.get('.cand-action-col button')
    expect(choice().text()).toContain(labels.nfoDirectShow.replace('{count}', '3'))
    vi.mocked(api.tvShowDetail).mockResolvedValue({ ...detail, show: { ...detail.show, episodeCount: 2 } })
    await wrapper.setProps({ scanRevision: 1 })
    await flushPromises()
    expect(api.tvShowDetail).toHaveBeenCalledTimes(2)
    expect(wrapper.getComponent({ name: 'ScraperModal' }).props('show').episodeCount).toBe(2)
    expect(choice().text()).toContain(labels.nfoDirectShow.replace('{count}', '4'))
    await choice().trigger('click')
    await flushPromises()
    expect(select).toHaveBeenCalledExactlyOnceWith('csrf', 1, '42', 4)
  })

  it('retains the synchronous season action separately from explicit background writes', async () => {
    await open()
    await heroButton(wrapper, labels.scrape).trigger('click'); await flushPromises()
    expect(api.scrapeTVSeason).toHaveBeenCalledExactlyOnceWith('csrf', 1, 0, 2)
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
    expect(wrapper.get('.unit-path').text()).toContain('Refreshed show')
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
