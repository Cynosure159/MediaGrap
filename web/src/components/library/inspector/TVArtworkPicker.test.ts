import { afterEach, describe, expect, it, vi } from 'vitest'
import { reactive, ref, shallowRef } from 'vue'
import { mount } from '@vue/test-utils'
import * as api from '@/api/library'
import { useTVArtwork } from '@/composables/useTVArtwork'
import TVArtworkPicker from './TVArtworkPicker.vue'

vi.mock('@/api/library', () => ({ tvArtworkPreviewUrl: vi.fn() }))
vi.mock('@/composables/useTVArtwork', () => ({ useTVArtwork: vi.fn() }))

const labels = {
  artworkPreview: 'Artwork preview',
  artworkFileWritten: 'Image files written.',
  artworkIndexUpdated: 'Catalog index updated.',
  artworkIndexPending: 'Catalog index pending.',
  artworkRetryIndex: 'Retry index only',
  artworkFailed: 'Artwork write failed.',
  artworkApply: 'Queue download',
  cancel: 'Cancel',
  scrapeFanart: 'Scrape artwork',
}

function plan(state: string, indexState?: string): api.TVArtworkPlan {
  return {
    id: 'tv-plan',
    showId: 9,
    state,
    indexState,
    retryable: state === 'failed',
    createdAt: '2026-09-01T00:00:00Z',
    assets: [{
      kind: 'poster',
      scope: 'show',
      sourceUrl: 'https://assets.fanart.tv/poster.jpg',
      targetPath: '/media/poster.jpg',
      conflict: false,
      willReplace: false,
    }],
  }
}

function mountPicker(current: api.TVArtworkPlan) {
  const artwork = {
    groups: shallowRef([]),
    selected: reactive<Record<string, string>>({}),
    plan: ref<api.TVArtworkPlan | null>(current),
    error: ref<string | null>(null),
    isLoading: ref(false),
    isApplying: ref(false),
    load: vi.fn(),
    scrape: vi.fn(),
    select: vi.fn(),
    preview: vi.fn(),
    apply: vi.fn(),
    retryIndex: vi.fn(),
    closePlan: vi.fn(),
  }
  vi.mocked(useTVArtwork).mockReturnValue(artwork as unknown as ReturnType<typeof useTVArtwork>)
  return mount(TVArtworkPicker, {
    props: {
      showId: 9,
      selection: { kind: 'show', showId: 9 },
      scopedArtwork: [],
      csrfToken: 'csrf',
      writable: true,
      labels,
    },
  })
}

describe('TVArtworkPicker', () => {
  afterEach(() => vi.clearAllMocks())

  it('shows the completed result without offering a second download', () => {
    const wrapper = mountPicker(plan('applied', 'updated'))

    expect(wrapper.text()).toContain('Image files written.')
    expect(wrapper.text()).toContain('Catalog index updated.')
    expect(wrapper.text()).not.toContain('Queue download')
    expect(wrapper.find('.plan-actions button.btn-primary').exists()).toBe(false)
    expect(wrapper.find('.plan-actions button.btn-outline').exists()).toBe(false)
    wrapper.unmount()
  })

  it('shows a failed plan with an index retry entry', () => {
    const wrapper = mountPicker(plan('failed', 'pending'))

    expect(wrapper.text()).toContain('Artwork write failed.')
    expect(wrapper.text()).toContain('Retry index only')
    expect(wrapper.text()).not.toContain('Queue download')
    wrapper.unmount()
  })
})
