import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import JobCenter from './JobCenter.vue'

const labels = new Proxy({} as Record<string, string>, { get: (_target, key) => String(key) })

describe('JobCenter', () => {
  it('shows active progress and emits cancellation', async () => {
    const wrapper = mount(JobCenter, {
      props: {
        labels,
        streamState: 'connected',
        jobs: [{ id: 7, kind: 'scan', state: 'running', progressCurrent: 2, progressTotal: 4, message: 'Scanning', errorMessage: '' }],
      },
    })
    expect(wrapper.find('.live-tag').exists()).toBe(true)
    await wrapper.setProps({ streamState: 'reconnecting' })
    expect(wrapper.find('.live-tag').exists()).toBe(false)
    expect(wrapper.text()).toContain('Scanning')
    expect(wrapper.find('.progress-track span').attributes('style')).toContain('50%')
    await wrapper.find('button').trigger('click')
    expect(wrapper.emitted('cancel')).toEqual([[7]])
  })

  it('shows an empty running filter when only queued jobs exist', async () => {
    const wrapper = mount(JobCenter, { props: { labels, streamState: 'connected', jobs: [
      { id: 1, state: 'queued', progressCurrent: 0, message: 'Waiting', errorMessage: '' },
    ] } })
    const tabs = wrapper.findAll('[role="tab"]')
    await tabs.find(tab => tab.text().includes('runningJobs'))!.trigger('click')
    expect(wrapper.find('.active-jobs-section').exists()).toBe(false)
    expect(wrapper.get('.empty-state').text()).toBe('noMatchingJobs')
    await tabs.find(tab => tab.text().includes('queuedJobs'))!.trigger('click')
    expect(wrapper.get('.active-jobs-section').text()).toContain('Waiting')
  })

  it('offers retry only for retryable history', async () => {
    const wrapper = mount(JobCenter, {
      props: {
        labels,
        streamState: 'reconnecting',
        jobs: [
          { id: 8, kind: 'scan', state: 'failed', progressCurrent: 0, progressTotal: 0, message: '', errorMessage: 'disk error' },
          { id: 9, kind: 'scan', state: 'succeeded', progressCurrent: 1, progressTotal: 1, message: 'done', errorMessage: '' },
        ],
      },
    })
    await wrapper.setProps({ jobs: [
      ...wrapper.props('jobs'),
      { id: 10, kind: 'automation_task', state: 'interrupted', progressCurrent: 0, message: '', errorMessage: '' },
      { id: 11, kind: 'automation_apply', state: 'failed', progressCurrent: 0, message: '', errorMessage: '' },
    ] })
    expect(wrapper.text()).toContain('retryScopedTask')
    expect(wrapper.text()).toContain('reviewNewPlan')
    const buttons = wrapper.findAll('button')
    expect(buttons).toHaveLength(1)
    await buttons[0].trigger('click')
    expect(wrapper.emitted('retry')).toEqual([[8]])
  })
  it.each(['interrupted', 'failed', 'cancelled'])('points a %s rename to a new preview', state => {
    const wrapper = mount(JobCenter, { props: { labels, streamState: 'connected', jobs: [
      { id: 12, kind: 'rename_execute', state, progressCurrent: 1, message: '', errorMessage: '' },
    ] } })
    expect(wrapper.find('.btn-retry').exists()).toBe(false)
    expect(wrapper.get('.recovery-hint').text()).toBe('reviewRenamePlan')
  })

  it('never offers generic retry for TV season jobs', () => {
    const wrapper = mount(JobCenter, { props: { labels, streamState: 'connected', jobs: [
      { id: 10, kind: 'tv_season_scrape', state: 'failed', progressCurrent: 1, message: '', errorMessage: '' },
      { id: 11, kind: 'tv_season_scrape', state: 'interrupted', progressCurrent: 0, message: '', errorMessage: '' },
    ] } })
    expect(wrapper.findAll('.btn-retry')).toHaveLength(0)
    expect(wrapper.text()).toContain('tvJobSeasonHint')
  })

})
