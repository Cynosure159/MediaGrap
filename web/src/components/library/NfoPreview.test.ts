import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import NfoPreview from './NfoPreview.vue'

import { labels, previewPlan } from './test/inspectorControls'

describe('NfoPreview', () => {
  it('renders write plan details and xml content', () => {
    const wrapper = mount(NfoPreview, {
      props: {
        plan: {
          ...previewPlan,
          id: 'plan-123',
          mediaItemId: 1,
          targetPath: '/media/movie.nfo',
          content: '<?xml version="1.0"?><movie><title>Test</title></movie>',
          state: 'previewed',
          createdAt: '2026-09-01T00:00:00Z',
          conflict: false,
          willReplace: true,
        },
        applying: false,
        labels,
      },
    })

    expect(wrapper.text()).toContain('/media/movie.nfo')
    expect(wrapper.text()).toContain('<movie><title>Test</title></movie>')
    expect(wrapper.find('.badge-replace').exists()).toBe(true)
  })

  it('shows the server original and the changed lines as plain text', async () => {
    const plan = {
      ...previewPlan, willReplace: true,
      original: '<movie>\n<plot>Before</plot>\n</movie>',
      content: '<movie>\n<plot>A &amp; B</plot>\n</movie>',
    }
    const wrapper = mount(NfoPreview, { props: { plan, labels, applying: false } })
    const view = (label: string) => wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
    await view(labels.nfoOriginal)
    expect(wrapper.get('code').text()).toBe(plan.original)
    await view(labels.nfoChanges)
    expect(wrapper.get('del').text()).toBe('- <plot>Before</plot>')
    expect(wrapper.get('ins').text()).toBe('+ <plot>A &amp; B</plot>')
    await wrapper.setProps({ plan: { ...plan, original: plan.content } })
    expect(wrapper.get('pre').text()).toBe(labels.nfoUnchanged)
    await view(labels.nfoProposed)
    expect(wrapper.get('code').text()).toBe(plan.content)
    wrapper.unmount()
  })

  it('displays conflict banner and disables apply button on conflict', () => {
    const wrapper = mount(NfoPreview, {
      props: {
        plan: {
          ...previewPlan,
          id: 'plan-conflict',
          mediaItemId: 1,
          targetPath: '/media/symlink.nfo',
          content: '<movie/>',
          state: 'previewed',
          createdAt: '2026-09-01T00:00:00Z',
          conflict: true,
          willReplace: false,
        },
        applying: false,
        labels,
      },
    })

    expect(wrapper.find('.banner-conflict').exists()).toBe(true)
    const applyBtn = wrapper.find('.btn-primary')
    expect(applyBtn.attributes('disabled')).toBeDefined()
  })

  it('emits apply event when apply button is clicked', async () => {
    const wrapper = mount(NfoPreview, {
      props: {
        plan: {
          ...previewPlan,
          id: 'plan-ok',
          mediaItemId: 1,
          targetPath: '/media/movie.nfo',
          content: '<movie/>',
          state: 'previewed',
          createdAt: '2026-09-01T00:00:00Z',
          conflict: false,
          willReplace: false,
        },
        applying: false,
        labels,
      },
    })

    await wrapper.find('.btn-primary').trigger('click')
    expect(wrapper.emitted('apply')).toHaveLength(1)
  })

  it('emits close event when close button or cancel button is clicked', async () => {
    const wrapper = mount(NfoPreview, {
      props: {
        plan: {
          ...previewPlan,
          id: 'plan-ok',
          mediaItemId: 1,
          targetPath: '/media/movie.nfo',
          content: '<movie/>',
          state: 'previewed',
          createdAt: '2026-09-01T00:00:00Z',
          conflict: false,
          willReplace: false,
        },
        applying: false,
        labels,
      },
    })

    await wrapper.find('.close-btn').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)

    await wrapper.find('.dialog-footer .btn-ghost').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(2)
  })
})
