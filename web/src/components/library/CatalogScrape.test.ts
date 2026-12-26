import { flushPromises, mount } from '@vue/test-utils'
import { shallowRef } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RequestError } from '@/api/client'
import * as api from '@/api/library'
import { useLibrary } from '@/composables/useLibrary'
import LibraryWorkspace from './LibraryWorkspace.vue'
import { movieDetail, showDetail } from './test/inspectorFixtures'
import { heroButton, labels, previewPlan } from './test/inspectorControls'

vi.mock('@/composables/useLibrary', () => ({ useLibrary: vi.fn() }))

const item = { id: 1, sourceId: 1, titleHint: 'North', yearHint: 2024, relativePath: 'North' }
const candidate = { id: '42', title: 'North', originalTitle: '', overview: '', posterUrl: '', year: 2024 }
const failed = { planId: 'second', state: 'failed', targetPath: 'season.nfo', seasonNumber: 2, retryable: true, nfoWritten: false }

function catalog(mediaKind: 'movies' | 'shows', inspect = false) {
  const refreshMedia = vi.fn()
  const refreshTVShows = vi.fn()
  const tvShowItems = shallowRef([{ ...item, seasonCount: 2, episodeCount: 6 }])
  vi.mocked(useLibrary).mockReturnValue({
    scanRevision: shallowRef(0), scanning: shallowRef(false),
    jobItems: shallowRef([]), sourceItems: shallowRef([]),
    mediaItems: shallowRef([{ ...item, relativePath: 'North.mkv', sidecars: [], modifiedAt: '', fileSize: 9 }]),
    tvShowItems,
    error: shallowRef(null), hasSources: shallowRef(true), sourcesLoaded: shallowRef(true),
    refresh: vi.fn(), refreshMedia, refreshTVShows,
  } as unknown as ReturnType<typeof useLibrary>)
  const wrapper = mount(LibraryWorkspace, {
    props: { csrfToken: 'csrf', username: '', labels, mediaKind },
    global: { stubs: { MovieInspector: !inspect, TVShowInspector: !inspect, teleport: true } },
  })
  return { wrapper, refreshMedia, refreshTVShows, tvShowItems }
}

afterEach(() => vi.restoreAllMocks())

describe('catalog scrape results', () => {
  it.each(['failed', 'previewed'])('retries only the unwritten %s file after an automatic show match', async state => {
    const auditFailed = state === 'previewed'
    const search = vi.spyOn(api, 'tvShowCandidates').mockResolvedValue({ items: [candidate] })
    const select = vi.spyOn(api, 'selectTVShowCandidate').mockRejectedValue(new RequestError('partial', auditFailed ? 500 : 409, auditFailed ? 'nfo_audit_failed' : 'nfo_write_failed', {
      metadataSaved: true, nfoWritten: false, auditFailed, results: [
        { ...failed, planId: 'first', seasonNumber: 1, state: 'applied', retryable: false, nfoWritten: true },
        { ...failed, state },
      ],
    }))
    const apply = vi.spyOn(api, 'applyNfo').mockResolvedValue({
      ...previewPlan, id: failed.planId, state: 'applied', metadataSaved: true, nfoWritten: true,
    })
    const { wrapper, refreshTVShows } = catalog('shows')
    try {
      await wrapper.get('.media-row').trigger('contextmenu')
      const action = wrapper.get('[role="menuitem"]')
      expect(action.text()).toContain(labels.nfoDirectShow.replace('{count}', '9'))
      await action.trigger('click')
      await flushPromises()
      const status = wrapper.get('[role=alert]')
      expect(status.text()).toContain(labels.nfoLibrarySaved)
      if (auditFailed) expect(status.text()).toContain(labels.nfo_audit_failed)
      expect(status.text()).toContain('S02 · season.nfo')
      expect(status.text()).toContain('S01 · season.nfo')
      expect(status.text()).toContain(labels.nfoWritten)
      expect(status.findAll('li button')).toHaveLength(1)
      await status.get('li button').trigger('click')
      await flushPromises()
      expect(search).toHaveBeenCalledExactlyOnceWith(1, 'North')
      expect(select).toHaveBeenCalledExactlyOnceWith('csrf', 1, '42', 9)
      expect(apply).toHaveBeenCalledExactlyOnceWith('csrf', 'second')
      expect(wrapper.get('.write-status[role=status]').text()).toContain(labels.nfoWritten)
      expect(refreshTVShows).toHaveBeenCalledTimes(2)
    } finally { wrapper.unmount() }
  })

  it.each(['manual', 'automatic'])('requires a new choice for a changed %s show scope', async mode => {
    let finish!: () => void
    vi.spyOn(api, 'tvShowCandidates').mockImplementation(() => new Promise(resolve => {
      finish = () => resolve({ items: [candidate] })
    }))
    const select = vi.spyOn(api, 'selectTVShowCandidate').mockResolvedValue({
      metadataSaved: true, nfoWritten: true, results: [
        { ...failed, targetPath: 'North/Season 01/season.nfo', planId: 'first', state: 'applied', retryable: false, nfoWritten: true },
        { ...failed, targetPath: 'North/Season 02/season.nfo', state: 'applied', retryable: false, nfoWritten: true },
      ],
    } as Awaited<ReturnType<typeof api.selectTVShowCandidate>>)
    const { wrapper, tvShowItems } = catalog('shows')
    try {
      await wrapper.get('.media-row').trigger('contextmenu')
      const actions = wrapper.findAll('[role=menuitem]')
      await (mode === 'automatic' ? actions[0]! : actions.find(action => action.text() === labels.contextScrape)!).trigger('click')
      if (mode === 'manual') {
        finish()
        await flushPromises()
        expect(wrapper.get('[role=dialog] .cand-action-col button').text()).toContain(labels.nfoDirectShow.replace('{count}', '9'))
      }
      tvShowItems.value = [{ ...tvShowItems.value[0]!, episodeCount: 7 }]
      if (mode === 'automatic') finish()
      await flushPromises()
      expect(select).not.toHaveBeenCalled()
      const choice = wrapper.get('[role=dialog] .cand-action-col button')
      expect(choice.text()).toContain(labels.nfoDirectShow.replace('{count}', '10'))
      await choice.trigger('click')
      await flushPromises()
      expect(select).toHaveBeenCalledExactlyOnceWith('csrf', 1, '42', 10)
      const results = wrapper.get('.write-status details')
      expect(results.attributes('open')).toBeUndefined()
      expect(results.text()).toContain('North/Season 01/season.nfo')
      expect(results.text()).toContain('North/Season 02/season.nfo')
      expect(results.find('button').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })

  it('labels the single file on manual selection and keeps provider failures separate from writes', async () => {
    vi.spyOn(api, 'candidates').mockResolvedValue({ items: [candidate] })
    const select = vi.spyOn(api, 'selectCandidate').mockRejectedValue(new RequestError('offline', 502, 'provider_unavailable'))
    const { wrapper, refreshMedia } = catalog('movies')
    try {
      await wrapper.get('.media-row').trigger('contextmenu')
      const actions = wrapper.findAll('[role="menuitem"]')
      expect(actions[0]!.text()).toContain(labels.nfoDirectMovie)
      await actions.find(button => button.text() === labels.contextScrape)!.trigger('click')
      await flushPromises()
      const choose = wrapper.get('[role=dialog] .cand-action-col button')
      expect(choose.text()).toContain(labels.nfoDirectMovie)
      expect(select).not.toHaveBeenCalled()
      await choose.trigger('click')
      await flushPromises()
      expect(select).toHaveBeenCalledExactlyOnceWith('csrf', 1, '42')
      expect(wrapper.get('[role=alert]').text()).toBe(labels.provider_unavailable)
      expect(wrapper.find('.write-status').exists()).toBe(false)
      expect(refreshMedia).not.toHaveBeenCalled()
    } finally { wrapper.unmount() }
  })

  it('ignores a delayed automatic match after navigating to another movie', async () => {
    let finish!: () => void
    vi.spyOn(api, 'candidates').mockImplementation(() => new Promise(resolve => {
      finish = () => resolve({ items: [candidate] })
    }))
    const select = vi.spyOn(api, 'selectCandidate')
    const { wrapper } = catalog('movies')
    try {
      await wrapper.get('.media-row').trigger('contextmenu')
      await wrapper.get('[role=menuitem]').trigger('click')
      await wrapper.setProps({ selectedMovieId: 2 })
      finish()
      await flushPromises()
      expect(select).not.toHaveBeenCalled()
      expect(wrapper.find('[role=dialog]').exists()).toBe(false)
    } finally { wrapper.unmount() }
  })
})

function partialWrite(planId: string, targetPath: string) {
  return new RequestError('partial', 409, 'nfo_write_failed', {
    metadataSaved: true, nfoWritten: false, results: [{ ...failed, planId, targetPath, seasonNumber: undefined }],
  })
}

describe('inspector and catalog write ownership', () => {
  const inspection: api.MediaInspection = {
    probeStatus: 'unavailable', cached: false, format: { name: '', durationSeconds: 0, bitRate: 0 },
    video: [], audio: [], subtitles: [], files: [],
  }
  it.each(['movies', 'shows'] as const)('keeps the explicit %s match when an earlier automatic search returns', async mediaKind => {
    vi.spyOn(api, 'mediaDetail').mockResolvedValue(movieDetail(1))
    vi.spyOn(api, 'mediaInspection').mockResolvedValue(inspection)
    vi.spyOn(api, 'tvShowDetail').mockResolvedValue(showDetail)
    let finish!: () => void
    const search = mediaKind === 'movies' ? 'candidates' : 'tvShowCandidates'
    vi.spyOn(api, search).mockImplementationOnce(() => new Promise(resolve => {
      finish = () => resolve({ items: [candidate] })
    })).mockResolvedValue({ items: [{ ...candidate, id: '77', title: 'Explicit match' }] })
    const select = vi.spyOn(api, mediaKind === 'movies' ? 'selectCandidate' : 'selectTVShowCandidate')
      .mockResolvedValue({ ...movieDetail(1).metadata, ...showDetail.metadata, metadataSaved: true, nfoWritten: true })
    const { wrapper } = catalog(mediaKind, true)
    try {
      await wrapper.setProps(mediaKind === 'movies' ? { selectedMovieId: 1 } : { selectedTvSelection: { kind: 'show', showId: 1 } })
      await flushPromises()
      await wrapper.get('.media-row').trigger('contextmenu')
      await wrapper.get('[role=menuitem]').trigger('click')
      await heroButton(wrapper, labels.scrape).trigger('click')
      await flushPromises()
      await wrapper.get('[role=dialog] .cand-action-col button').trigger('click')
      await flushPromises()
      finish()
      await flushPromises()
      expect(select.mock.calls.map(call => call[2])).toEqual(['77'])
      expect(wrapper.findAll('.write-status')).toHaveLength(1)
      expect(wrapper.get('.write-status').text()).toContain('Explicit match')
    } finally { wrapper.unmount() }
  })

  it('keeps separate retry plans when two movie selections finish out of order', async () => {
    vi.spyOn(api, 'mediaDetail').mockImplementation(async id => movieDetail(id))
    vi.spyOn(api, 'mediaInspection').mockResolvedValue(inspection)
    vi.spyOn(api, 'candidates').mockResolvedValue({ items: [candidate] })
    let finish!: () => void
    const select = vi.spyOn(api, 'selectCandidate').mockImplementationOnce(() => new Promise((_, reject) => {
      finish = () => reject(partialWrite('one', 'Movie1.nfo'))
    })).mockRejectedValueOnce(partialWrite('two', 'Movie2.nfo'))
    const retry = vi.spyOn(api, 'applyNfo').mockResolvedValue({ ...previewPlan, id: 'one', state: 'applied', nfoWritten: true, metadataSaved: true })
    const { wrapper, refreshMedia } = catalog('movies', true)
    try {
      for (const selectedMovieId of [1, 2]) {
        await wrapper.setProps({ selectedMovieId })
        await flushPromises()
        await heroButton(wrapper, labels.scrape).trigger('click')
        await flushPromises()
        await wrapper.get('[role=dialog] .cand-action-col button').trigger('click')
        if (selectedMovieId === 1) await wrapper.get('[role=dialog] .modal-close-btn').trigger('click')
        await flushPromises()
      }
      finish()
      await flushPromises()
      expect(wrapper.get('h1').text()).toContain('Movie 2')
      expect(refreshMedia).toHaveBeenCalledExactlyOnceWith('')
      await wrapper.setProps({ selectedMovieId: 1 })
      await flushPromises()
      const rows = wrapper.findAll('.write-status')
      expect(rows).toHaveLength(2)
      await rows.find(row => row.text().includes('Movie1.mkv'))!.get('li button').trigger('click')
      await flushPromises()
      expect(retry).toHaveBeenCalledExactlyOnceWith('csrf', 'one')
      expect(select).toHaveBeenCalledTimes(2)
      expect(wrapper.get('.write-status[role=alert]').text()).toContain('Movie2.nfo')
      expect(wrapper.get('.write-status[role=status]').text()).toContain('Movie1.nfo')
    } finally { wrapper.unmount() }
  })

  it.each(['candidate', 'confirmation'])('preserves a late TV %s result without changing the new show', async mode => {
    vi.spyOn(api, 'tvShowDetail').mockImplementation(async id => ({
      ...showDetail, show: { ...showDetail.show, id, relativePath: 'Folder ' + id },
      metadata: { ...showDetail.metadata, showId: id, title: 'Show ' + id },
    }))
    vi.spyOn(api, 'tvShowCandidates').mockResolvedValue({ items: [candidate] })
    vi.spyOn(api, 'previewTVNfoPlans').mockImplementation(async (_, edit) => ({ items: [{ ...previewPlan, id: 'first', tvEdit: edit }] }))
    let finish!: () => void
    const pending = new Promise<never>((_, reject) => {
      finish = () => reject(partialWrite('first', 'Folder 1/tvshow.nfo'))
    })
    const select = vi.spyOn(api, 'selectTVShowCandidate').mockReturnValue(pending)
    const apply = vi.spyOn(api, 'applyNfo')
    if (mode === 'confirmation') apply.mockReturnValueOnce(pending)
    apply.mockResolvedValue({ ...previewPlan, id: 'first', state: 'applied', nfoWritten: true, metadataSaved: true })
    const { wrapper, refreshTVShows } = catalog('shows', true)
    try {
      await wrapper.setProps({ selectedTvSelection: { kind: 'show', showId: 1 } })
      await flushPromises()
      if (mode === 'candidate') {
        await heroButton(wrapper, labels.scrape).trigger('click')
        await flushPromises()
        await wrapper.get('.cand-action-col button').trigger('click')
      } else {
        await heroButton(wrapper, labels.edit).trigger('click')
        await wrapper.get('.edit-title-input').setValue('Edited')
        await heroButton(wrapper, labels.previewTvNfo).trigger('click')
        await flushPromises()
        await wrapper.get('[role=dialog] .btn-primary').trigger('click')
      }
      await wrapper.setProps({ selectedTvSelection: { kind: 'show', showId: 2 } })
      await flushPromises()
      finish()
      await flushPromises()
      expect(wrapper.get('h1.main-title').text()).toBe('Show 2')
      expect(refreshTVShows).toHaveBeenCalledExactlyOnceWith('')
      expect(wrapper.get('.write-status strong').text()).toContain('Folder 1')
      await wrapper.get('.write-status li button').trigger('click')
      await flushPromises()
      expect(apply).toHaveBeenLastCalledWith('csrf', 'first')
      expect(select).toHaveBeenCalledTimes(mode === 'candidate' ? 1 : 0)
      expect(wrapper.get('.write-status[role=status]').text()).toContain('Folder 1/tvshow.nfo')
      expect(wrapper.get('h1.main-title').text()).toBe('Show 2')
    } finally { wrapper.unmount() }
  })
})
