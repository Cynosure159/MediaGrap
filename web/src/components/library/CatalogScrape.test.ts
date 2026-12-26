import { flushPromises, mount } from '@vue/test-utils'
import { shallowRef } from 'vue'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RequestError } from '@/api/client'
import * as api from '@/api/library'
import { useLibrary } from '@/composables/useLibrary'
import LibraryWorkspace from './LibraryWorkspace.vue'
import { labels, previewPlan } from './test/inspectorControls'

vi.mock('@/composables/useLibrary', () => ({ useLibrary: vi.fn() }))

const item = { id: 1, sourceId: 1, titleHint: 'North', yearHint: 2024, relativePath: 'North' }
const candidate = { id: '42', title: 'North', originalTitle: '', overview: '', posterUrl: '', year: 2024 }
const failed = { planId: 'second', state: 'failed', targetPath: 'season.nfo', seasonNumber: 2, retryable: true, nfoWritten: false }

function catalog(mediaKind: 'movies' | 'shows') {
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
    global: { stubs: { MovieInspector: true, TVShowInspector: true, teleport: true } },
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
