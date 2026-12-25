import type { VueWrapper } from '@vue/test-utils'
import type { WritePlan } from '@/api/types'
import { useLocale } from '@/composables/useLocale'

export const labels = useLocale().t.value

export const previewPlan: WritePlan = {
  id: 'plan', mediaItemId: 1, targetPath: 'Movie1.nfo', original: '', content: '<movie/>',
  state: 'previewed', conflict: false, willReplace: false,
  metadataSaved: false, nfoWritten: false, retryable: false,
}

export const inspectorStubs = {
  MovieInspectorHero: false,
  MovieNfoTab: false,
  NfoPreview: false,
  NfoWriteStatus: false,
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
  const button = wrapper.get('.inspector-hero').findAll('button').find(button =>
    button.text() === label || button.element.querySelector('span')?.textContent === label,
  )
  if (!button) throw new Error(`Missing Hero button: ${label}`)
  return button
}
