import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import InspectorToolbar from './InspectorToolbar.vue'

const labels = {
  overview: 'Overview',
  artworkTab: 'Artwork',
  castTab: 'Cast',
  nfoRaw: 'NFO raw',
  fileAudit: 'File audit',
  edit: 'Edit',
  saveAndWriteNfo: 'Save & write NFO',
  scrape: 'Scrape',
  lock: 'Lock',
  locked: 'Locked',
  backToList: 'Back to list',
}

describe('InspectorToolbar', () => {
  it('renders all 5 tabs and indicates the active tab', () => {
    const wrapper = mount(InspectorToolbar, {
      props: {
        activeTab: 'artwork',
        hasDetail: true,
        isWritable: true,
        isEditing: false,
        isSaving: false,
        isScraping: false,
        isLocked: false,
        labels,
      },
    })

    const tabs = wrapper.findAll('.tab-btn')
    expect(tabs).toHaveLength(5)
    expect(wrapper.find('.tab-btn--active').text()).toContain('Artwork')
  })

  it('emits selectTab when a tab button is clicked', async () => {
    const wrapper = mount(InspectorToolbar, {
      props: {
        activeTab: 'overview',
        hasDetail: true,
        isWritable: true,
        isEditing: false,
        isSaving: false,
        isScraping: false,
        isLocked: false,
        labels,
      },
    })

    const castTab = wrapper.findAll('.tab-btn')[2]
    await castTab.trigger('click')

    expect(wrapper.emitted('selectTab')).toHaveLength(1)
    expect(wrapper.emitted('selectTab')?.[0]).toEqual(['cast'])
  })

  it('emits scrape and toggleEdit actions in view mode', async () => {
    const wrapper = mount(InspectorToolbar, {
      props: {
        activeTab: 'overview',
        hasDetail: true,
        isWritable: true,
        isEditing: false,
        isSaving: false,
        isScraping: false,
        isLocked: false,
        labels,
      },
    })

    const editBtn = wrapper.find('.btn.btn-outline')
    await editBtn.trigger('click')
    expect(wrapper.emitted('toggleEdit')).toHaveLength(1)

    const scrapeBtn = wrapper.find('.btn.btn-scrape')
    await scrapeBtn.trigger('click')
    expect(wrapper.emitted('scrape')).toHaveLength(1)
  })

  it('supports the movie field-lock toolbar without implying TV marker persistence', async () => {
    const wrapper = mount(InspectorToolbar, {
      props: {
        activeTab: 'overview', hasDetail: true, isWritable: true, isEditing: true,
        isSaving: false, isScraping: false, isLocked: false, labels,
        hideLock: true, saveLabel: labels.saveAndWriteNfo,
      },
    })
    expect(wrapper.find('.btn-lock').exists()).toBe(false)
    expect(wrapper.get('.btn-save').text()).toBe('Save & write NFO')
    await wrapper.setProps({ hideLock: false, saveLabel: undefined })
    const marker = wrapper.get('.btn-lock')
    expect(marker.text()).toBe('Temporary marker')
    expect(marker.attributes('title')).toContain('not saved and does not protect metadata')
    await marker.trigger('click')
    expect(wrapper.emitted('toggleLock')).toHaveLength(1)
    wrapper.unmount()
  })

  it('emits close when back button is clicked', async () => {
    const wrapper = mount(InspectorToolbar, {
      props: {
        activeTab: 'overview',
        hasDetail: false,
        isWritable: false,
        isEditing: false,
        isSaving: false,
        isScraping: false,
        isLocked: false,
        labels,
      },
    })

    await wrapper.find('.mobile-back-btn').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
