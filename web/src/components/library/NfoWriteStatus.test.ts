import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import NfoWriteStatus from './NfoWriteStatus.vue'

const labels: Record<string, string> = {
  nfoLibrarySaved: 'Library saved',
  nfoLibraryNotSaved: 'Library not saved',
  nfoWritten: 'File written',
  nfoIncomplete: 'File not written',
  nfoIndexUpdated: 'Index updated',
  nfoIndexPending: 'Index pending',
  nfoNeedsManualReview: 'Needs manual review',
  nfoFileResults: 'Files ({count})',
  nfoRetryIndex: 'Retry index only',
  nfoRetryWrite: 'Retry file only',
  nfoDismiss: 'Dismiss',
  nfoNotWritten: 'File not written',
  nfo_needs_review: 'Needs review',
  nfo_stale: 'Preview expired',
}

describe('NfoWriteStatus', () => {
  it('reports an index pending result and emits an index-only retry', async () => {
    const wrapper = mount(NfoWriteStatus, {
      props: {
        labels,
        disabled: false,
        outcome: {
          metadataSaved: true,
          nfoWritten: true,
          indexState: 'pending',
          results: [{
            planId: 'nfo-plan',
            targetPath: 'movie.nfo',
            state: 'applied',
            nfoWritten: true,
            retryable: false,
            indexState: 'pending',
          }],
        },
      },
    })

    expect(wrapper.text()).toContain('Library saved')
    expect(wrapper.text()).toContain('File written')
    expect(wrapper.text()).toContain('Index pending')
    await wrapper.get('button.btn-outline').trigger('click')
    expect(wrapper.emitted('retryIndex')).toEqual([[expect.objectContaining({ planId: 'nfo-plan' })]])
    wrapper.unmount()
  })
})
