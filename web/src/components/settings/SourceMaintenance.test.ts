import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import SourceMaintenance from './SourceMaintenance.vue'

vi.mock('@/api/library', () => ({ missingPaths: vi.fn(), startRelocation: vi.fn(), relocationPreview: vi.fn(), job: vi.fn(), applyRelocation: vi.fn() }))
const props = { source: { id: 3, rootPath: '/media/old' } as api.Source, csrfToken: 'fixture', labels: { missingFiles: 'Missing', nextMissing: 'Next', previewRoot: 'Preview', loadPreview: 'Load', applyRoot: 'Confirm' } }

describe('source maintenance', () => {
  it('uses the previewed job id and requires a new preview after an edit', async () => {
    const wrapper = mount(SourceMaintenance, { props })
    const button = (label: string) => wrapper.findAll('button').find(b => b.text() === label)!
    vi.mocked(api.startRelocation).mockResolvedValue({ id: 7 } as api.Job)
    vi.mocked(api.job).mockResolvedValue({ state: 'succeeded' } as api.Job)
    vi.mocked(api.relocationPreview).mockResolvedValue({ jobId: 7, oldRoot: '/media/old', newRoot: '/media/new', found: 2, absent: 1, missingExamples: ['gone.mkv'] })
    vi.mocked(api.applyRelocation).mockResolvedValue({ scanId: 8 })
    await wrapper.get('input').setValue('/media/new')
    await button('Preview').trigger('click'); await flushPromises()
    expect(api.startRelocation).toHaveBeenCalledWith(3, '/media/new', 'fixture')
    await button('Load').trigger('click'); await flushPromises()
    expect(wrapper.text()).toContain('gone.mkv')
    await wrapper.get('input').setValue('/media/other')
    expect(button('Confirm')).toBeUndefined()
    await button('Load').trigger('click'); await flushPromises()
    await button('Confirm').trigger('click'); await flushPromises()
    expect(api.applyRelocation).toHaveBeenCalledWith(3, 7, 'fixture')
    expect(wrapper.emitted('relocated')).toHaveLength(1)
  })
  it('requests the next page using the server cursor', async () => {
    vi.mocked(api.missingPaths).mockResolvedValueOnce({ items: [{ id: 6, path: 'first.mkv' }], next: 6 }).mockResolvedValueOnce({ items: [{ id: 9, path: 'last.mkv' }], next: 0 })
    const wrapper = mount(SourceMaintenance, { props })
    await wrapper.get('button').trigger('click'); await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'Next')!.trigger('click'); await flushPromises()
    expect(api.missingPaths).toHaveBeenLastCalledWith(3, 6)
    expect(wrapper.text()).toContain('last.mkv')
    expect(wrapper.text()).not.toContain('first.mkv')
  })
})
