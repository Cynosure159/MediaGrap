import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TVShowTreeItem from './TVShowTreeItem.vue'

describe('TVShowTreeItem tracking coverage', () => {
  it('renders only aired uncovered episodes from the remote tracking snapshot', () => {
    const wrapper = mount(TVShowTreeItem, {
      props: {
        show: {
          id: 1,
          sourceId: 1,
          relativePath: 'Show',
          titleHint: 'Show',
          yearHint: null,
          seasonCount: 1,
          episodeCount: 3,
        },
        expanded: true,
        selected: null,
        labels: { seasonFormat: 'Season {n}', episodes: 'episodes', episodeMissing: 'Missing', missingEpisodes: 'Missing' },
        detail: {
          show: { id: 1, sourceId: 1, relativePath: 'Show', titleHint: 'Show', yearHint: null, seasonCount: 1, episodeCount: 3 },
          episodes: [
            { id: 1, sourceId: 1, relativePath: 'Show/S01E01-E02.mkv', titleHint: 'One', yearHint: null, fileSize: 1, modifiedAt: '', sidecars: [{ relativePath: 'Show/S01E01-E02.nfo', kind: 'nfo', valid: false }], seasonNumber: 1, episodeStart: 1, episodeEnd: 2 },
            { id: 2, sourceId: 1, relativePath: 'Show/S01E04.mkv', titleHint: 'Four', yearHint: null, fileSize: 1, modifiedAt: '', sidecars: [], seasonNumber: 1, episodeStart: 4, episodeEnd: 4 },
          ],
          artwork: [],
          writable: false,
          metadata: { showId: 1, provider: 'tmdb', providerId: '42', title: 'Show', originalTitle: '', year: null, overview: '', genres: [], posterUrl: '', backdropUrl: '', rating: null, votes: null, status: '', network: '', cast: [], episodes: [] },
          metadataOrigin: 'draft',
          tracking: {
            showId: 1,
            sourceId: 1,
            relativePath: 'Show',
            provider: 'tmdb',
            providerId: '42',
            state: 'ready',
            coverage: 'known',
            dataAt: '2026-12-26T00:00:00Z',
            seasons: [{ seasonNumber: 1, status: 'missing_aired', remoteEpisodeCount: 5, coveredCount: 3, offlineCount: 0, episodes: [
              { seasonNumber: 1, episodeNumber: 3, code: 'S01E03', title: 'Missing aired', airDate: '2026-01-15', status: 'missing_aired', special: false },
              { seasonNumber: 1, episodeNumber: 5, code: 'S01E05', title: 'Unaired', airDate: '2099-01-01', status: 'unaired', special: false },
            ] }],
          },
        },
      },
    })
    expect(wrapper.get('.episode-row .dot').classes()).toContain('dot-off')
    expect(wrapper.text()).toContain('S01E03')
    expect(wrapper.text()).not.toContain('S01E05')
    expect(wrapper.findAll('.episode-row .row-more-button')).toHaveLength(2)
    expect(wrapper.get('.episode-row--missing').find('button').exists()).toBe(false)
  })
})
