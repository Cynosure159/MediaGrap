import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import TVSeasonJobPanel from '@/components/library/inspector/TVSeasonJobPanel.vue'
import { useLocale } from '@/composables/useLocale'
import type { TVJobResult } from '@/api/types'
const result: TVJobResult = {
  job: { id: 7, state: 'interrupted', progressCurrent: 2, progressTotal: 3, message: '', errorMessage: '' },
  showId: 1, seasonNumber: 0, provider: 'tmdb', providerId: '42', counts: { pending: 0, running: 0, succeeded: 1, failed: 1, needs_review: 1 }, needsReview: true, retryEligible: true,
  targets: [{ id: 1, kind: 'episode', mediaItemId: 2, episodeNumber: 1, targetPath: 'Synthetic/S00E01.nfo', status: 'needs_review', metadataSaved: true, nfoWritten: false, errorMessage: 'interrupted_intent' }],
}
const props = { scopeKey: '1:0', history: [result], result, verified: true, busy: false, loading: false, canStart: true, canRetry: true, error: null, mutationUncertain: false }
describe('TVSeasonJobPanel', () => {
  it.each(['en', 'zh-CN'] as const)('discloses partial writes and review-only ambiguity in %s', locale => {
    const { t, setLocale } = useLocale(); setLocale(locale)
    const wrapper = mount(TVSeasonJobPanel, { props: { ...props, labels: t.value } })
    expect(wrapper.text()).toContain(t.value.tvJobNeedsReview)
    expect(wrapper.text()).toContain(t.value.tvJobPartial)
    expect(wrapper.text()).toContain(t.value.tvJobNfoUnconfirmed)
    expect(wrapper.text()).toContain('interrupted_intent')
    expect(wrapper.text()).toContain(t.value.tvJobRetryNote)
    wrapper.unmount(); setLocale('en')
  })
  it('requires explicit write confirmation, resets it on navigation, and respects write gating', async () => {
    const labels = useLocale().t.value
    const wrapper = mount(TVSeasonJobPanel, { props: { ...props, labels } })
    await wrapper.findAll('button')[0]!.trigger('click')
    expect(wrapper.emitted('start')).toBeUndefined()
    expect(wrapper.text()).toContain(labels.tvJobConfirm)
    await wrapper.setProps({ scopeKey: '2:1' })
    expect(wrapper.find('.confirmation').exists()).toBe(false)
    await wrapper.findAll('button')[0]!.trigger('click')
    await wrapper.setProps({ canStart: false, canRetry: false })
    expect(wrapper.find('.confirmation .btn-primary').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ canStart: true })
    await wrapper.find('.confirmation .btn-primary').trigger('click')
    expect(wrapper.emitted('start')).toEqual([[]])
  })
  it('bounds rendered targets to 50 and exposes native disclosure and pagination controls', async () => {
    const labels = useLocale().t.value
    const wrapper = mount(TVSeasonJobPanel, { props: { ...props, labels, result: { ...result, targets: Array.from({ length: 101 }, (_, i) => ({ ...result.targets[0]!, id: i, targetPath: `Synthetic/${i}.nfo` })) } } })
    expect(wrapper.find('summary').text()).toContain('101')
    expect(wrapper.findAll('.targets li')).toHaveLength(50)
    await wrapper.findAll('button').find(button => button.text() === labels.tvJobNext)!.trigger('click')
    expect(wrapper.find('.targets code').text()).toBe('Synthetic/50.nfo')
  })
})
