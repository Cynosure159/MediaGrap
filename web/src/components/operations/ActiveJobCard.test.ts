import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ActiveJobCard from './ActiveJobCard.vue'
import type { Job } from '@/api/types'

const labels = {
  cancelJob: 'Cancel',
  jobKind_scan: 'Library scan',
  jobState_running: 'Running',
  jobState_queued: 'Queued',
  jobProcessedCount: '{count} processed',
}

function job(overrides: Partial<Job> = {}): Job {
  return {
    id: 12,
    kind: 'scan',
    state: 'running',
    progressCurrent: 0,
    progressTotal: 0,
    message: 'Indexing media files',
    errorMessage: '',
    ...overrides,
  }
}

describe('ActiveJobCard', () => {
  it('shows an indeterminate animated bar and localized processed count when no total is known', () => {
    const wrapper = mount(ActiveJobCard, {
      props: { job: job({ progressCurrent: 1525 }), labels },
    })
    expect(wrapper.find('.progress-track--indeterminate').exists()).toBe(true)
    expect(wrapper.text()).toContain('Running')
    expect(wrapper.text()).toContain('1,525 processed')
    expect(wrapper.text()).not.toContain('0%')
    expect(wrapper.text()).not.toContain('—')
    expect(wrapper.get('.progress-track').attributes('aria-valuenow')).toBeUndefined()
  })

  it('shows determinate percentage and current/total when a total is known', () => {
    const wrapper = mount(ActiveJobCard, {
      props: { job: job({ progressCurrent: 2, progressTotal: 4 }), labels },
    })
    expect(wrapper.find('.progress-track--indeterminate').exists()).toBe(false)
    expect(wrapper.text()).toContain('50%')
    expect(wrapper.text()).toContain('2 / 4')
    expect(wrapper.get('.progress-track span').attributes('style')).toContain('50%')
  })
})
