import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import InspectorToolbar from './InspectorToolbar.vue'
import { useLocale } from '@/composables/useLocale'

const labels = useLocale().t.value

describe('InspectorToolbar', () => {
  it('exposes a full accessible label and indicates the current workshop', () => {
    const wrapper = mount(InspectorToolbar, { props: { activeTab: 'artwork', hasDetail: true, labels } })
    const tabs = wrapper.get('nav').findAll('button')
    expect(tabs.map(tab => tab.attributes('aria-label'))).toEqual([
      labels.overview, labels.artworkTab, labels.castTab, labels.nfoRaw, labels.fileAudit,
    ])
    expect(tabs[3].get('.short-label').text()).toBe('NFO')
    expect(wrapper.get('[aria-current="page"]').attributes('title')).toBe(labels.artworkTab)
  })

  it('emits each selected workshop only when there is a detail', async () => {
    const wrapper = mount(InspectorToolbar, { props: { activeTab: 'overview', hasDetail: false, labels } })
    for (const tab of wrapper.findAll('button')) {
      expect(tab.element.disabled).toBe(true)
      await tab.trigger('click')
    }
    expect(wrapper.emitted('selectTab')).toBeUndefined()
    await wrapper.setProps({ hasDetail: true })
    for (const tab of wrapper.findAll('button')) await tab.trigger('click')
    expect(wrapper.emitted('selectTab')).toEqual([['overview'], ['artwork'], ['cast'], ['nfo'], ['files']])
  })
})
