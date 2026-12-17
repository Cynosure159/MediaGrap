import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import MovieOverviewTab, { type MovieDraft } from './MovieOverviewTab.vue'
import MovieInspectorHero from './MovieInspectorHero.vue'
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
    const hero = mount(MovieInspectorHero, { props: { draft: value, item, isEditing: true, primaryAction: true, labels: t.value } })
    try {
      const titleLocks = hero.findAllComponents(MovieFieldLock)
      const bodyLocks = wrapper.findAllComponents(MovieFieldLock)
      const controls = [...titleLocks, ...bodyLocks]
      expect(controls.map(control => control.props('field'))).toEqual(['title', 'originalTitle', 'overview', 'year', 'genres', 'directors', 'writers', 'studios'])
      expect(wrapper.get('[role="note"]').text()).toBe(t.value.movieLocksHelp)
      for (const control of controls) {
        const button = control.get('button')
        expect(button.attributes('type')).toBe('button')
        expect(button.attributes('aria-label')).toBe(`${t.value.movieFieldLock}: ${control.props('fieldLabel')}`)
        expect(button.attributes('aria-pressed')).toBe(String(value.lockedFields.includes(control.props('field'))))
        expect(button.attributes('disabled')).toBeUndefined()
        await button.trigger('click')
      }
      expect(hero.emitted('toggleLock')?.flat()).toEqual(titleLocks.map(control => control.props('field')))
      expect(wrapper.emitted('toggleLock')?.flat()).toEqual(bodyLocks.map(control => control.props('field')))
      // Manual editing remains possible while protected, including null/empty values.
      await hero.get(`input[aria-label="${t.value.movieOriginalTitle}"]`).setValue('Manual original title')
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
      await hero.setProps({ locksDisabled: true })
      for (const button of hero.findAll('[data-lock-field]')) expect(button.attributes('disabled')).toBeDefined()
      await wrapper.setProps({ locksDisabled: true })
      for (const button of wrapper.findAll('[data-lock-field]')) expect(button.attributes('disabled')).toBeDefined()
    } finally {
      hero.unmount()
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

describe('MovieInspectorHero text-first title and logo status', () => {
  it('renders localized h1 instead of ClearLogo, deduplicates originalTitle, and tracks Logo status from clearlogo/logo sidecars only', async () => {
    const { t, setLocale } = useLocale()
    setLocale('zh-CN')
    const movieDraft = { ...draft(), title: '皇家赌场', originalTitle: 'Casino Royale', lockedFields: [] as string[] }
    const withLogo: MediaItem = {
      ...item,
      sidecars: [{ relativePath: 'Casino Royale.clearlogo.png', kind: 'image' }],
    }
    const hero = mount(MovieInspectorHero, {
      props: { draft: movieDraft, item: withLogo, isEditing: false, primaryAction: true, labels: t.value },
    })
    try {
      expect(hero.get('h1.main-title').text()).toBe('皇家赌场')
      expect(hero.find('.hero-clearlogo').exists()).toBe(false)
      expect(hero.get('p.sub-title').text()).toBe('Casino Royale')

      const logoItem = hero.findAll('.hero-health-item').find(node => node.text().includes(t.value.logo))
      expect(logoItem).toBeDefined()
      expect(logoItem!.get('[role="img"]').attributes('aria-label')).toBe(t.value.assetPresent)

      await hero.setProps({ draft: { ...movieDraft, originalTitle: '皇家赌场' } })
      expect(hero.find('.sub-title').exists()).toBe(false)
      await hero.setProps({ draft: { ...movieDraft, originalTitle: '皇家赌场', lockedFields: ['originalTitle'] } })
      expect(hero.get('.sub-title').text()).toBe(t.value.movieOriginalTitle)
      expect(hero.get('[data-lock-field="originalTitle"]').attributes('aria-pressed')).toBe('true')

      await hero.setProps({
        item: { ...item, sidecars: [{ relativePath: 'clearart.png', kind: 'image' }, { relativePath: 'Logo Story-poster.png', kind: 'image' }] },
      })
      const logoAfterClearart = hero.findAll('.hero-health-item').find(node => node.text().includes(t.value.logo))
      expect(logoAfterClearart!.get('[role="img"]').attributes('aria-label')).toBe(t.value.assetMissing)
    } finally {
      hero.unmount()
      setLocale('en')
    }
  })
})
