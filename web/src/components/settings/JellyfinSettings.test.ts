import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import type { Settings } from '@/api/types'
import JellyfinSettings from './JellyfinSettings.vue'

vi.mock('@/api/library', () => ({ saveSettings: vi.fn() }))

const settings = {
  jellyfinEnabled: false,
  jellyfinUrl: '',
  jellyfinApiKeyConfigured: false,
} as Settings

describe('Jellyfin settings', () => {
  beforeEach(() => vi.clearAllMocks())

  it('saves explicit enablement and keeps the key out of rendered settings', async () => {
    vi.mocked(api.saveSettings).mockResolvedValue({ ...settings, jellyfinEnabled: true, jellyfinUrl: 'http://jellyfin.local:8096', jellyfinApiKeyConfigured: true })
    const wrapper = mount(JellyfinSettings, { props: { settings, csrfToken: 'csrf', locale: 'en' } })
    const inputs = wrapper.findAll('input')
    await inputs[0]!.setValue(true)
    await inputs[1]!.setValue('http://jellyfin.local:8096')
    await inputs[2]!.setValue('jellyfin-test-key')
    await wrapper.find('button').trigger('click')
    await flushPromises()

    expect(api.saveSettings).toHaveBeenCalledWith('csrf', {
      jellyfinEnabled: true,
      jellyfinUrl: 'http://jellyfin.local:8096',
      jellyfinApiKey: 'jellyfin-test-key',
      clearJellyfinApiKey: false,
    })
    expect(wrapper.text()).not.toContain('jellyfin-test-key')
    expect(wrapper.emitted('saved')).toHaveLength(1)
    wrapper.unmount()
  })

  it('renders a clear control for a configured key', () => {
    const wrapper = mount(JellyfinSettings, {
      props: { settings: { ...settings, jellyfinApiKeyConfigured: true }, csrfToken: 'csrf', locale: 'zh-CN' },
    })
    expect(wrapper.text()).toContain('清除已保存的 API Key')
    wrapper.unmount()
  })
})
