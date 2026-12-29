import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import CatalogActiveJobBanner from './CatalogActiveJobBanner.vue'
import type { Job } from '@/api/library'

const labels = {
  jobKind_scan: 'Library scan',
  jobKind_artwork_download: 'Artwork download',
  jobState_running: 'Running',
  jobState_queued: 'Queued',
  jobProcessedCount: '{count} processed',
  jobQueuedCount: '{count} queued',
  jobActiveCount: '{count} active',
  viewAllJobs: 'Job Center',
  loading: 'Loading…',
}

function job(overrides: Partial<Job> = {}): Job {
  return {
    id: 7,
    kind: 'scan',
    state: 'running',
    progressCurrent: 0,
    progressTotal: 0,
    message: 'Indexing media files',
    errorMessage: '',
    ...overrides,
  }
}

describe('CatalogActiveJobBanner', () => {
  it('shows localized running scan progress with an indeterminate bar and queued count', () => {
    const wrapper = mount(CatalogActiveJobBanner, {
      props: {
        job: job({ progressCurrent: 1525 }),
        labels,
        queuedCount: 2,
        activeCount: 3,
      },
    })
    expect(wrapper.text()).toContain('Library scan · #7')
    expect(wrapper.text()).toContain('Running')
    expect(wrapper.text()).toContain('Indexing media files')
    expect(wrapper.text()).toContain('1,525 processed')
    expect(wrapper.text()).toContain('2 queued')
    expect(wrapper.text()).toContain('3 active')
    expect(wrapper.find('.job-progress-track--indeterminate').exists()).toBe(true)
    expect(wrapper.get('a').attributes('href')).toBe('/jobs')
    expect(wrapper.get('a').text()).toBe('Job Center')
  })

  it('navigates to the Job Center through the router while keeping the href fallback', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/movies', component: { template: '<div />' } },
        { path: '/jobs', name: 'jobs', component: { template: '<div />' } },
      ],
    })
    await router.push('/movies')
    await router.isReady()
    const wrapper = mount(CatalogActiveJobBanner, {
      props: { job: job(), labels },
      global: { plugins: [router] },
    })
    const link = wrapper.get('a')
    expect(link.attributes('href')).toBe('/jobs')
    await link.trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.name).toBe('jobs')
  })

  it('shows determinate progress when the total is known', () => {
    const wrapper = mount(CatalogActiveJobBanner, {
      props: {
        job: job({ progressCurrent: 1500, progressTotal: 3000 }),
        labels,
      },
    })
    expect(wrapper.find('.job-progress-track--indeterminate').exists()).toBe(false)
    expect(wrapper.text()).toContain('1,500 / 3,000 · 50%')
    expect(wrapper.get('.job-progress-track span').attributes('style')).toContain('50%')
  })

  it('localizes queued state instead of printing the raw state', () => {
    const wrapper = mount(CatalogActiveJobBanner, {
      props: { job: job({ kind: 'artwork_download', state: 'queued', message: '' }), labels },
    })
    expect(wrapper.text()).toContain('Artwork download · #7')
    expect(wrapper.text()).toContain('Queued')
    expect(wrapper.text()).not.toContain('queued')
    expect(wrapper.text()).toContain('Loading…')
  })
})
