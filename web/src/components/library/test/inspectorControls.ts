import type { VueWrapper } from '@vue/test-utils'
import { useLocale } from '@/composables/useLocale'

export const labels = useLocale().t.value

export const inspectorStubs = {
  MovieInspectorHero: false,
  TVInspectorHero: false,
  InspectorHero: false,
  MobileEditActions: false,
  InspectorToolbar: false,
  MovieFieldLock: false,
  MetadataForm: false,
  MovieOverviewTab: false,
  TVOverviewTab: false,
}

export function heroButton(wrapper: VueWrapper, label: string) {
  const button = wrapper.get('.inspector-hero').findAll('button').find(button => button.text() === label)
  if (!button) throw new Error(`Missing Hero button: ${label}`)
  return button
}
