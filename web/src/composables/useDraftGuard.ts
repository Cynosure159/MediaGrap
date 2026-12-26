import { onScopeDispose, shallowRef } from 'vue'
import { useRouter } from 'vue-router'

export interface DraftGuardInspector {
  isDraftDirty: () => boolean
  isDraftSavePending?: () => boolean
  saveDraftToLibrary: () => Promise<boolean>
  discardDraft: () => void
}

export type DraftGuardChoice = 'continue' | 'discard' | 'save'

/** Coordinates route changes with the active inspector's unsaved database draft. */
export function useDraftGuard(getInspector: () => DraftGuardInspector | null) {
  const router = useRouter()
  const dialogOpen = shallowRef(false)
  const saving = shallowRef(false)
  let resolveNavigation: ((allow: boolean) => void) | undefined
  let removeGuard: (() => void) | undefined

  if (router) {
    removeGuard = router.beforeEach((to, from) => {
      if (to.fullPath === from.fullPath) return true
      const inspector = getInspector()
      if (!inspector || typeof inspector.isDraftDirty !== 'function' || inspector.isDraftSavePending?.() || !inspector.isDraftDirty()) return true
      dialogOpen.value = true
      return new Promise<boolean>((resolve) => {
        resolveNavigation = resolve
      })
    })
  }

  async function choose(choice: DraftGuardChoice) {
    const inspector = getInspector()
    if (choice === 'continue') {
      dialogOpen.value = false
      resolveNavigation?.(false)
      resolveNavigation = undefined
      return
    }
    if (!inspector || typeof inspector.discardDraft !== 'function' || typeof inspector.saveDraftToLibrary !== 'function') {
      dialogOpen.value = false
      resolveNavigation?.(true)
      resolveNavigation = undefined
      return
    }
    if (choice === 'discard') {
      inspector.discardDraft()
      dialogOpen.value = false
      resolveNavigation?.(true)
      resolveNavigation = undefined
      return
    }
    saving.value = true
    let saved = false
    try {
      saved = await inspector.saveDraftToLibrary()
    } finally {
      saving.value = false
    }
    if (!saved) return
    dialogOpen.value = false
    resolveNavigation?.(true)
    resolveNavigation = undefined
  }

  onScopeDispose(() => {
    removeGuard?.()
    resolveNavigation?.(false)
  })

  return { dialogOpen, saving, choose }
}
