import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import MovieOverviewTab, { type MovieDraft } from './MovieOverviewTab.vue'
import MovieFieldLock from './MovieFieldLock.vue'
import { useLocale } from '@/composables/useLocale'
import type { MediaItem } from '@/api/types'

function draft(): MovieDraft {
  return {
    title: 'Synthetic movie', originalTitle: '', year: null, overview: '',
    runtimeMinutes: null, genres: [], posterUrl: '', backdropUrl: '',
    director: '', writers: '', studio: '', rating: 0, votes: 0, contentRating: '', cast: [],
    lockedFields: ['originalTitle', 'year', 'overview', 'genres'],
  }
}
const item: MediaItem = {
  id: 1, sourceId: 1, relativePath: 'Synthetic.mkv', titleHint: 'Filename hint', yearHint: 2024,
  fileSize: 1, modifiedAt: '', sidecars: [], posterUrl: '',
}

describe('MovieOverviewTab field lock controls', () => {
  it.each(['en', 'zh-CN'] as const)('labels native keyboard controls and save-before-protection semantics in %s', async locale => {
    const { t, setLocale } = useLocale()
    setLocale(locale)
    const value = draft()
    const wrapper = mount(MovieOverviewTab, { props: { draft: value, item, isEditing: true, labels: t.value } })
    try {
      const controls = wrapper.findAllComponents(MovieFieldLock)
      expect(controls.map(control => control.props('field'))).toEqual(['title', 'originalTitle', 'year', 'genres', 'directors', 'writers', 'studios', 'overview'])
      expect(wrapper.get('[role="note"]').text()).toBe(t.value.movieLocksHelp)
      for (const control of controls) {
        const button = control.get('button')
        expect(button.attributes('type')).toBe('button')
        expect(button.attributes('aria-label')).toBe(`${t.value.movieFieldLock}: ${control.props('fieldLabel')}`)
        expect(button.attributes('aria-pressed')).toBe(String(value.lockedFields.includes(control.props('field'))))
        expect(button.attributes('disabled')).toBeUndefined()
        await button.trigger('click')
      }
      expect(wrapper.emitted('toggleLock')?.map(args => args[0])).toEqual(controls.map(control => control.props('field')))
      // Manual editing remains possible while protected, including null/empty values.
      await wrapper.get(`input[aria-label="${t.value.movieOriginalTitle}"]`).setValue('Manual original title')
      await wrapper.get(`textarea[aria-label="${t.value.plotSummary}"]`).setValue('Manual plot')
      const year = wrapper.get('input[type="number"]')
      await year.setValue('0')
      expect(value.year).toBe(0)
      await year.setValue('')
      expect(value.year).toBeNull()
      const genres = wrapper.get(`input[aria-label="${t.value.genres}"]`)
      await genres.setValue('Drama, Action')
      expect(value.genres).toEqual(['Drama', 'Action'])
      await genres.setValue('')
      expect(value.genres).toEqual([])
      expect(value.originalTitle).toBe('Manual original title')
      expect(value.overview).toBe('Manual plot')
      await wrapper.setProps({ locksDisabled: true })
      for (const button of wrapper.findAll('[data-lock-field]')) expect(button.attributes('disabled')).toBeDefined()
    } finally {
      wrapper.unmount()
      setLocale('en')
    }
  })

  it('shows persisted pressed state in view mode without implying a filename year is a locked null value', () => {
    const wrapper = mount(MovieOverviewTab, { props: { draft: draft(), item, isEditing: false, labels: {} } })
    try {
      expect(wrapper.get('[data-lock-field="year"]').attributes('aria-pressed')).toBe('true')
      expect(wrapper.get('[data-lock-field="year"]').attributes('disabled')).toBeDefined()
      expect(wrapper.text()).not.toContain('2024')
    } finally { wrapper.unmount() }
  })
})
