import { readonly, shallowRef, watch } from 'vue'
import { mediaInspection, type MediaInspection } from '@/api/library'

export function useMediaInspection(itemId: () => number | null) {
  const inspection = shallowRef<MediaInspection | null>(null)
  const isLoading = shallowRef(false)
  const error = shallowRef<string | null>(null)

  watch(itemId, async (id, _, onCleanup) => {
    inspection.value = null
    error.value = null
    isLoading.value = !!id
    if (!id) return
    const controller = new AbortController()
    const { signal } = controller
    onCleanup(() => controller.abort())
    try {
      const result = await mediaInspection(id, signal)
      if (!signal.aborted) inspection.value = result
    } catch (caught) {
      if (!signal.aborted) error.value = caught instanceof Error ? caught.message : 'Unable to inspect media'
    } finally {
      if (!signal.aborted) isLoading.value = false
    }
  }, { immediate: true })

  return { inspection: readonly(inspection), isLoading: readonly(isLoading), error: readonly(error) }
}
