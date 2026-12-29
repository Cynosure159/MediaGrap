import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import SourceDiscoveryPanel from './SourceDiscoveryPanel.vue'

vi.mock('@/api/library', () => ({
  tvDiscovery: vi.fn(),
  confirmTVDiscovery: vi.fn(),
  reassignTVDiscovery: vi.fn(),
  revokeTVDiscovery: vi.fn(),
}))

const source = {
  id: 7,
  name: 'Family TV',
  rootPath: '/media',
  sourceType: 'tv' as const,
  enabled: true,
  itemCount: 2,
  writable: false,
  permissions: 'dr-xr-xr-x',
  scanMode: 'incremental' as const,
  scheduleEnabled: false,
  scheduleIntervalMinutes: 1440,
}

const candidate = (mediaItemId: number, relativePath: string, state: api.TVDiscoveryCandidate['state'] = 'pending', showPath = 'Example Show'): api.TVDiscoveryCandidate => ({
  mediaItemId,
  sourceId: 7,
  relativePath,
  titleHint: relativePath,
  showPath,
  showTitle: 'Example Show',
  seasonNumber: 1,
  episodeStart: mediaItemId,
  episodeEnd: mediaItemId,
  state,
  ambiguous: false,
  writable: false,
})

describe('source discovery panel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('confirms a whole season from a read-only mount', async () => {
    vi.mocked(api.tvDiscovery).mockResolvedValue({ items: [candidate(1, 'Example Show/Season 01/01.mkv'), candidate(2, 'Example Show/Season 01/02.mkv')] })
    vi.mocked(api.confirmTVDiscovery).mockResolvedValue({ items: [] })

    const wrapper = mount(SourceDiscoveryPanel, {
      props: {
        source,
        csrfToken: 'csrf',
        labels: {
          tvDiscovery: 'TV discovery candidates',
          discoveryReadOnly: 'Read-only mount',
          discoveryConfirmSeason: 'Confirm season',
          discoveryReassign: 'Reassign',
          discoveryRevoke: 'Revoke',
          discoveryShowName: 'Show name',
          season: 'Season',
          episodes: 'episodes',
        },
      },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Read-only mount')
    await wrapper.find('input').setValue('Example Show')
    await wrapper.findAll('button').find((button) => button.text() === 'Confirm season')!.trigger('click')
    await flushPromises()

    expect(api.confirmTVDiscovery).toHaveBeenCalledWith('csrf', 7, {
      mediaItemIds: [1, 2],
      showPath: 'Example Show',
      showTitle: 'Example Show',
      seasonNumber: 1,
    })
  })

  it('keeps confirmed candidates available for explicit reassignment', async () => {
    vi.mocked(api.tvDiscovery).mockResolvedValue({ items: [candidate(3, 'Example Show/Season 01/03.mkv', 'confirmed')] })
    vi.mocked(api.reassignTVDiscovery).mockResolvedValue({ items: [] })

    const wrapper = mount(SourceDiscoveryPanel, {
      props: {
        source,
        csrfToken: 'csrf',
        labels: {
          tvDiscovery: 'TV discovery candidates',
          discoveryReassign: 'Reassign',
          discoveryRevoke: 'Revoke',
          discoveryShowName: 'Show name',
          season: 'Season',
          episodes: 'episodes',
        },
      },
    })
    await flushPromises()

    expect(wrapper.text()).toContain('Reassign')
    expect(wrapper.text()).not.toContain('Confirm season')
    await wrapper.find('input').setValue('Renamed Show')
    await wrapper.findAll('button').find((button) => button.text() === 'Reassign')!.trigger('click')
    await flushPromises()

    expect(api.reassignTVDiscovery).toHaveBeenCalledWith('csrf', 7, {
      mediaItemIds: [3],
      showPath: 'Example Show',
      showTitle: 'Renamed Show',
      seasonNumber: 1,
    })
    expect(api.confirmTVDiscovery).not.toHaveBeenCalled()
  })

  it('keeps a root-level show path during reassignment', async () => {
    vi.mocked(api.tvDiscovery).mockResolvedValue({ items: [candidate(4, 'Root Show.S01E01.mkv', 'confirmed', '.')] })
    vi.mocked(api.reassignTVDiscovery).mockResolvedValue({ items: [] })

    const wrapper = mount(SourceDiscoveryPanel, {
      props: {
        source,
        csrfToken: 'csrf',
        labels: {
          tvDiscovery: 'TV discovery candidates',
          discoveryReassign: 'Reassign',
          discoveryRevoke: 'Revoke',
          discoveryShowName: 'Show name',
          season: 'Season',
          episodes: 'episodes',
        },
      },
    })
    await flushPromises()

    expect(wrapper.find('.discovery-path').text()).toBe('Root Show.S01E01.mkv')
    await wrapper.find('input').setValue('Renamed Root Show')
    await wrapper.findAll('button').find((button) => button.text() === 'Reassign')!.trigger('click')
    await flushPromises()

    expect(api.reassignTVDiscovery).toHaveBeenCalledWith('csrf', 7, {
      mediaItemIds: [4],
      showPath: '.',
      showTitle: 'Renamed Root Show',
      seasonNumber: 1,
    })
  })
})
