import { computed, reactive, shallowRef, watch } from 'vue'
import type { TVEditFields, TVSelection, TVShowDetail } from '@/api/types'

type TVDraftState = TVEditFields & { lockedFields: string[] }

export function tvScopeKey(selection: TVSelection) {
  if (selection.kind === 'show') return `show:${selection.showId}`
  const season = `${selection.showId}:${selection.seasonNumber}`
  return selection.kind === 'season' ? `season:${season}` : `episode:${season}:${selection.episodeId}`
}

export function useTVEditDraft(
  selection: () => TVSelection | null,
  detail: () => TVShowDetail | null,
  seasonName: (number: number) => string,
) {
  const pending = new Map<string, Partial<TVEditFields>>()
  const draft = shallowRef(reactive<TVDraftState>({ title: '', overview: '', lockedFields: [] }))
  const clean = shallowRef({ ...draft.value })
  const draftIsDirty = computed(() =>
    draft.value.title !== clean.value.title || draft.value.overview !== clean.value.overview,
  )

  function fields(): TVDraftState {
    const target = selection()
    const data = detail()
    if (!target || !data || data.show.id !== target.showId) return { title: '', overview: '', lockedFields: [] }
    const meta = data.metadata
    if (target.kind === 'show') {
      return { title: meta.title || data.show.titleHint, overview: meta.overview || '', lockedFields: [...(meta.lockedFields || [])] }
    }
    if (target.kind === 'season') {
      const season = meta.seasons?.find(item => item.seasonNumber === target.seasonNumber)
      return { title: season?.title || seasonName(target.seasonNumber), overview: season?.overview || '', lockedFields: [...(meta.lockedFields || [])] }
    }
    const file = data.episodes.find(item => item.id === target.episodeId && item.seasonNumber === target.seasonNumber)
    const episode = meta.episodes.find(item =>
      item.seasonNumber === target.seasonNumber && item.episodeNumber === file?.episodeStart,
    )
    return {
      title: episode?.title || file?.titleHint || file?.relativePath.split('/').pop() || '',
      overview: episode?.overview || '',
      lockedFields: [...(meta.lockedFields || [])],
    }
  }

  function changedFields(): Partial<TVEditFields> {
    const changes: Partial<TVEditFields> = {}
    if (draft.value.title !== clean.value.title) changes.title = draft.value.title
    if (draft.value.overview !== clean.value.overview) changes.overview = draft.value.overview
    return changes
  }

  function resetDraft(changes?: Partial<TVEditFields>) {
    clean.value = fields()
    draft.value = reactive({ ...clean.value, ...changes })
  }

  // A different scope can have been updated while the previous one was edited.
  function refreshDraft() {
    resetDraft(changedFields())
  }

  watch(() => {
    const target = selection()
    return target && tvScopeKey(target)
  }, (key, previous) => {
    if (previous && draftIsDirty.value) pending.set(previous, changedFields())
    resetDraft(key ? pending.get(key) : undefined)
    if (key) pending.delete(key)
  }, { flush: 'sync' })

  function markSaved(target: TVSelection) {
    const key = tvScopeKey(target)
    pending.delete(key)
    const current = selection()
    if (current && key === tvScopeKey(current)) clean.value = { ...draft.value }
  }

  return { draft, draftIsDirty, resetDraft, refreshDraft, markSaved }
}
