import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import TVTrackingPanel from './TVTrackingPanel.vue'

const labels: Record<string, string> = {
  tvTrackingEyebrow: 'FOLLOW-UP',
  tvTrackingTitle: 'Episode coverage',
  tvTrackingRefresh: 'Refresh tracking',
  tvTrackingDataAt: 'Data as of {time}',
  tvTrackingKnown: 'Coverage known',
  tvTrackingUnknown: 'Coverage unknown',
  tvTrackingLocation: 'Original show',
  tvTrackingStatus_missing_aired: 'Aired episode missing',
  tvTrackingStatus_unaired: 'Unaired',
  tvTrackingStatus_special: 'Special',
}

const tracking = {
  showId: 1,
  sourceId: 2,
  relativePath: 'Synthetic Show',
  provider: 'tmdb',
  providerId: '42',
  state: 'ready',
  coverage: 'known',
  dataAt: '2026-12-26T00:00:00Z',
  seasons: [{
    seasonNumber: 1,
    status: 'missing_aired',
    remoteEpisodeCount: 5,
    coveredCount: 3,
    offlineCount: 0,
    episodes: [
      { seasonNumber: 1, episodeNumber: 3, code: 'S01E03', title: 'Missing', airDate: '2026-01-15', status: 'missing_aired', special: false },
      { seasonNumber: 1, episodeNumber: 5, code: 'S01E05', title: 'Future', airDate: '2099-01-01', status: 'unaired', special: false },
    ],
  }, {
    seasonNumber: 0,
    status: 'special',
    remoteEpisodeCount: 1,
    coveredCount: 0,
    offlineCount: 0,
    episodes: [{ seasonNumber: 0, episodeNumber: 1, code: 'S00E01', title: 'Special', airDate: '', status: 'special', special: true }],
  }],
}

describe('TVTrackingPanel', () => {
  it('shows data time, original location, and all coverage distinctions', () => {
    const wrapper = mount(TVTrackingPanel, { props: { tracking, labels, canRefresh: true } })
    expect(wrapper.text()).toContain('Data as of 2026-12-26T00:00:00Z')
    expect(wrapper.text()).toContain('Original show · Synthetic Show')
    expect(wrapper.text()).toContain('Aired episode missing')
    expect(wrapper.text()).toContain('Unaired')
    expect(wrapper.text()).toContain('Special')
    expect(wrapper.get('button').text()).toBe('Refresh tracking')
  })

  it('emits an explicit refresh request and renders unknown coverage without data', async () => {
    const wrapper = mount(TVTrackingPanel, { props: { labels, canRefresh: true } })
    expect(wrapper.text()).toContain('Coverage unknown')
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('refresh')).toHaveLength(1)
  })
})
