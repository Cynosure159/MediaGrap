import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import { RequestError } from '@/api/client'
import { movieRenameDefault, tvRenameDefault } from '@/composables/useRenamePattern'
import { labels } from '../test/inspectorControls'
import RenamePlanner from './RenamePlanner.vue'

vi.mock('@/api/library', () => ({
  settings: vi.fn(async () => ({})),
  previewMediaRename: vi.fn(),
  previewTVRename: vi.fn(),
  applyRenamePlan: vi.fn(),
  job: vi.fn(),
  getRenamePlan: vi.fn(),
}))

const movie: api.RenamePlan = {
  id: 'north', mediaItemId: 1, pattern: movieRenameDefault, state: 'previewed', createdAt: '', warnings: [], hasConflicts: false,
  items: [
    { kind: 'directory', currentPath: 'Old', plannedPath: 'New', operation: 'rename_dir', conflict: false, status: 'pending' },
    { kind: 'video', currentPath: 'Old/North.mkv', plannedPath: 'New/North.mkv', operation: 'rename', conflict: false, status: 'pending' },
    { kind: 'subtitle', currentPath: 'Old/South.zh-Hans.srt', plannedPath: 'New/South.zh-Hans.srt', operation: 'move_with_dir', conflict: false, status: 'pending' },
  ],
}
const tv: api.RenamePlan = { ...movie, id: 'tv', tvShowId: 1, seasonNumber: 0, mediaItemId: undefined, pattern: tvRenameDefault }
const queued = { id: 15, state: 'queued', progressCurrent: 0, message: '', errorMessage: '' }
const movieTarget: api.RenameTarget = { kind: 'movie', mediaItemId: 1 }
const seasonTarget: api.RenameTarget = { kind: 'season', showId: 1, seasonNumber: 0 }

function open(target: api.RenameTarget = movieTarget) {
  return mount(RenamePlanner, { props: { target, labels, csrfToken: 'csrf', scopeLabel: 'North', scanRevision: 1 } })
}

const preview = '.pattern-action-row button'
const submit = '.sticky-action-bar .btn-primary'

beforeEach(() => {
  vi.mocked(api.previewMediaRename).mockResolvedValue(movie)
  vi.mocked(api.previewTVRename).mockResolvedValue(tv)
  vi.mocked(api.applyRenamePlan).mockResolvedValue(queued)
})
afterEach(() => { vi.resetAllMocks(); vi.useRealTimers() })

describe('rename confirmation', () => {
  it.each(['selection', 'template', 'scan'])('ignores an older movie preview after a change of %s', async change => {
    let resolve!: (value: api.RenamePlan) => void
    vi.mocked(api.previewMediaRename).mockReturnValueOnce(new Promise(done => { resolve = done }))
    const wrapper = open()
    await wrapper.get(preview).trigger('click')
    if (change === 'selection') await wrapper.setProps({ target: { kind: 'movie', mediaItemId: 2 } })
    if (change === 'template') await wrapper.get('.pattern-input').setValue('New title')
    if (change === 'scan') await wrapper.setProps({ scanRevision: 2 })
    resolve(movie)
    await flushPromises()
    expect(wrapper.find('.rename-plan-card').exists()).toBe(false)
    expect(wrapper.find(submit).exists()).toBe(false)
    expect(wrapper.get(preview).attributes('disabled')).toBeUndefined()
    expect(api.applyRenamePlan).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it.each([movieTarget, seasonTarget])('clears a displayed $kind plan immediately when editing the template', async target => {
    const wrapper = open(target)
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    expect(wrapper.find(submit).exists()).toBe(true)
    expect(wrapper.get('.rename-plan-card').text()).toContain('New/South.zh-Hans.srt')
    expect(wrapper.get('.operation-tag--move_with_dir').text()).toBe(labels.renameWithDir)
    await wrapper.get('.token-pill').trigger('click')
    expect(wrapper.find(submit).exists()).toBe(false)
    expect(api.applyRenamePlan).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('rejects a plan returned for a different season, including season zero', async () => {
    vi.mocked(api.previewTVRename).mockResolvedValue({ ...tv, seasonNumber: 1 })
    const wrapper = open(seasonTarget)
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    expect(api.previewTVRename).toHaveBeenCalledWith('csrf', 1, tvRenameDefault, { seasonNumber: 0 })
    expect(wrapper.get('[role=alert]').text()).toBe(labels.rename_scope_changed)
    expect(wrapper.find(submit).exists()).toBe(false)
    wrapper.unmount()
  })

  it('explains a lost episode range and blocks a conflicted plan', async () => {
    vi.mocked(api.previewTVRename).mockResolvedValue({
      ...tv, hasConflicts: true, warnings: ['episode_range'],
      items: [{ ...tv.items[1]!, conflict: true, operation: 'conflict', reason: 'target_conflict' }],
    })
    const wrapper = open(seasonTarget)
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    expect(wrapper.get('.plan-warning').text()).toBe(labels.rename_episode_range)
    expect(wrapper.get('.rename-row--conflict').text()).toContain(labels.rename_target_conflict)
    expect(wrapper.find(submit).exists()).toBe(false)
    wrapper.unmount()
  })

  it('gates a read-only or unavailable target including an already displayed preview', async () => {
    const wrapper = open()
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    await wrapper.setProps({ readOnly: true })
    expect(wrapper.find(submit).exists()).toBe(false)
    expect(wrapper.text()).toContain(labels.renameReadOnly)
    await wrapper.setProps({ readOnly: false, disabled: true })
    expect(wrapper.find(submit).exists()).toBe(false)
    expect(wrapper.get(preview).attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('refreshes a failed status read and shows partial results without replaying the move', async () => {
    vi.mocked(api.job).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ ...queued, state: 'failed' })
    vi.mocked(api.getRenamePlan).mockResolvedValue({
      ...movie, state: 'needs_review', items: movie.items.map((item, i) => ({ ...item, status: i ? 'needs_review' : 'success' })),
    })
    const wrapper = open()
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    await wrapper.get(submit).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(labels.renameStatusUnavailable)
    expect(wrapper.find(submit).exists()).toBe(false)
    await wrapper.get('.result-info button').trigger('click')
    await flushPromises()
    expect(api.applyRenamePlan).toHaveBeenCalledExactlyOnceWith('csrf', 'north')
    expect(api.getRenamePlan).toHaveBeenCalledExactlyOnceWith('north', expect.any(AbortSignal))
    expect(wrapper.get('.result-info').text()).toContain(labels.rename_needs_review)
    expect(wrapper.get('.rename-row--conflict').text()).toContain(labels.renameStatus_needs_review)
    expect(wrapper.find(submit).exists()).toBe(false)
    wrapper.unmount()
  })

  it('stops following the previous movie job on navigation', async () => {
    vi.useFakeTimers()
    vi.mocked(api.job).mockResolvedValue({ ...queued, state: 'running' })
    const wrapper = open()
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    await wrapper.get(submit).trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(labels.jobState_running)
    await wrapper.setProps({ target: { kind: 'movie', mediaItemId: 2 } })
    await vi.advanceTimersByTimeAsync(2500)
    expect(api.job).toHaveBeenCalledTimes(1)
    expect(wrapper.find('.rename-plan-card').exists()).toBe(false)
    wrapper.unmount()
  })

  it('discards a stale plan rejected at queue time', async () => {
    vi.mocked(api.applyRenamePlan).mockRejectedValueOnce(new RequestError('Changed', 409, 'rename_conflict'))
    const wrapper = open()
    await wrapper.get(preview).trigger('click')
    await flushPromises()
    await wrapper.get(submit).trigger('click')
    await flushPromises()
    expect(wrapper.get('[role=alert]').text()).toContain(labels.rename_conflict)
    expect(wrapper.find(submit).exists()).toBe(false)
    wrapper.unmount()
  })
})
