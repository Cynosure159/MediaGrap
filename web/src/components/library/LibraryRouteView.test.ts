import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { router } from '@/router'
import LibraryRouteView from './LibraryRouteView.vue'
import * as api from '@/api/library'
import TVShowInspector from './TVShowInspector.vue'

describe('LibraryRouteView', () => {
  afterEach(async () => {
    vi.restoreAllMocks()
    await router.push('/movies')
  })

  it('routes TV selection events emitted with the kebab-case listener name', async () => {
    await router.push('/shows?q=North&filter=multi_season&sort=year')
    const wrapper = mount(LibraryRouteView, {
      props: {
        mediaKind: 'shows',
        csrfToken: 'csrf',
        username: 'admin',
        labels: {},
      },
      global: {
        plugins: [router],
        stubs: {
          LibraryWorkspace: {
            props: ['labels'],
            emits: ['selectTvSelection'],
            template: '<button @click="$emit(\'selectTvSelection\', { kind: \'show\', showId: 42 })">select</button>',
          },
        },
      },
    })

    await wrapper.get('button').trigger('click')
    await flushPromises()

    expect(router.currentRoute.value.fullPath).toBe('/shows?show=42&q=North&filter=multi_season&sort=year')
    wrapper.unmount()
  })

  it('keeps the catalog when opening another movie at a requested tab and closing it', async () => {
    await router.push('/movies?movie=1&q=All+Shores&filter=poster_missing&sort=year')
    const wrapper = mount(LibraryRouteView, {
      props: { mediaKind: 'movies', csrfToken: 'csrf', username: 'admin', labels: {} },
      global: { plugins: [router], stubs: { LibraryWorkspace: true } },
    })
    wrapper.getComponent({ name: 'LibraryWorkspace' }).vm.$emit('selectMovie', 2, 'artwork')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?movie=2&q=All+Shores&filter=poster_missing&sort=year&tab=artwork')
    wrapper.getComponent({ name: 'LibraryWorkspace' }).vm.$emit('closeSelection')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?q=All+Shores&filter=poster_missing&sort=year')
    wrapper.unmount()
  })

  it('retains scan review context when switching inspector tabs', async () => {
    await router.push('/movies?movie=1&tab=nfo&todo=11&todoScan=7&todoSource=3&todoChange=added&todoReason=nfo_missing')
    const wrapper = mount(LibraryRouteView, {
      props: { mediaKind: 'movies', csrfToken: 'csrf', username: 'admin', labels: {} },
      global: { plugins: [router], stubs: { LibraryWorkspace: true } },
    })
    const workspace = wrapper.getComponent({ name: 'LibraryWorkspace' })
    workspace.vm.$emit('catalogChange', 'North', { filter: 'all', sort: 'title' })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?movie=1&q=North&tab=nfo&todo=11&todoScan=7&todoSource=3&todoChange=added&todoReason=nfo_missing')
    workspace.vm.$emit('selectTab', 'files')
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?movie=1&q=North&tab=files&todo=11&todoScan=7&todoSource=3&todoChange=added&todoReason=nfo_missing')
    workspace.vm.$emit('selectMovie', 2)
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?movie=2&q=North')
    wrapper.unmount()
  })

  it('restores the search from history without carrying movie filters into shows', async () => {
    vi.spyOn(api, 'sources').mockResolvedValue({ items: [{ id: 1, name: 'Media', rootPath: '/media', sourceType: 'mixed', enabled: true, itemCount: 1, writable: true, scanMode: 'incremental', scheduleEnabled: false, scheduleIntervalMinutes: 1440 }] })
    const movies = vi.spyOn(api, 'media').mockResolvedValue({ items: [], total: 0 })
    const shows = vi.spyOn(api, 'tvShows').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'jobs').mockResolvedValue({ items: [] })
    const historyRouter = createRouter({ history: createMemoryHistory(), routes: router.options.routes })
    await historyRouter.push('/movies?q=South')
    const wrapper = mount({
      template: '<RouterView csrf-token="csrf" username="admin" :labels="{}" />',
    }, {
      global: { plugins: [historyRouter], stubs: { MovieInspector: true, TVShowInspector: true } },
    })
    await flushPromises()
    await wrapper.get('.clear-btn').trigger('click')
    await flushPromises()
    expect(historyRouter.currentRoute.value.fullPath).toBe('/movies')
    shows.mockClear()
    await historyRouter.push('/shows')
    await flushPromises()
    expect(shows).toHaveBeenCalledExactlyOnceWith('')

    await historyRouter.push('/movies')
    await flushPromises()
    const input = wrapper.get('input.search-input')
    await input.setValue('North')
    await input.trigger('keydown.enter')
    await flushPromises()
    expect(historyRouter.currentRoute.value.fullPath).toBe('/movies?q=North')

    shows.mockClear()
    await historyRouter.push('/shows')
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input.search-input').element.value).toBe('')
    expect(shows).toHaveBeenCalledExactlyOnceWith('')

    historyRouter.back()
    await flushPromises()
    expect(wrapper.get<HTMLInputElement>('input.search-input').element.value).toBe('North')
    expect(movies).toHaveBeenLastCalledWith('North', 1, { filter: 'all', sort: 'title' }, expect.any(AbortSignal))
    wrapper.unmount()
  })

  it('keeps a direct TV selection rendered through the real workspace', async () => {
    vi.spyOn(api, 'sources').mockResolvedValue({ items: [{ id: 1, name: 'TV', rootPath: '/tv', sourceType: 'tv', enabled: true, itemCount: 1, writable: true, scanMode: 'incremental', scheduleEnabled: false, scheduleIntervalMinutes: 1440 }] })
    vi.spyOn(api, 'media').mockResolvedValue({ items: [], total: 0 })
    vi.spyOn(api, 'tvShows').mockResolvedValue({ items: [{ id: 1, sourceId: 1, relativePath: 'Show', titleHint: 'Show', yearHint: 2024, episodeCount: 1, seasonCount: 1 }] })
    vi.spyOn(api, 'jobs').mockResolvedValue({ items: [] })
    vi.spyOn(api, 'tvShowDetail').mockResolvedValue({
      show: { id: 1, sourceId: 1, relativePath: 'Show', titleHint: 'Show', yearHint: 2024, episodeCount: 1, seasonCount: 1 },
      episodes: [{ id: 10, sourceId: 1, relativePath: 'Show/S01E01.mkv', titleHint: 'Episode', yearHint: null, fileSize: 1, modifiedAt: '', sidecars: [], seasonNumber: 1, episodeStart: 1, episodeEnd: 1 }],
      artwork: [],
      writable: true,
      metadata: { showId: 1, provider: '', providerId: '', title: 'Show', originalTitle: '', year: 2024, overview: '', genres: [], posterUrl: '', backdropUrl: '', rating: null, votes: null, status: '', network: '', cast: [], episodes: [] },
      metadataOrigin: 'empty',
    })
    vi.spyOn(api, 'tvNfoRaw').mockResolvedValue({ exists: false, targetPath: '', content: '' })

    await router.push('/shows?show=1&season=1&episode=10')
    expect(router.currentRoute.value.name).toBe('shows')
    expect(router.currentRoute.value.query).toEqual({ show: '1', season: '1', episode: '10' })
    const wrapper = mount(LibraryRouteView, {
      props: { mediaKind: 'shows', csrfToken: 'csrf', username: 'admin', labels: {} },
      global: { plugins: [router] },
    })
    await flushPromises()

    expect(wrapper.findComponent(TVShowInspector).props('selection')).toEqual({ kind: 'episode', showId: 1, seasonNumber: 1, episodeId: 10 })
    expect(wrapper.find('.inspector-workspace').exists()).toBe(true)
    expect(wrapper.find('.workspace-shell').attributes('selected-tv-selection')).toBeUndefined()
    wrapper.unmount()
  })

})
