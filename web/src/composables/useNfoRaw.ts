import { onScopeDispose, shallowRef, watch } from 'vue'
import type { NfoRaw } from '@/api/types'

export function useNfoRaw(key: () => string | number | null, read: () => Promise<NfoRaw>) {
  const raw = shallowRef<NfoRaw | null>(null)
  const unreadable = shallowRef(false)
  let sequence = 0

  async function reload() {
    const request = ++sequence
    raw.value = null
    unreadable.value = false
    if (key() == null) return
    try {
      const result = await read()
      if (request === sequence) raw.value = result
    } catch {
      if (request === sequence) unreadable.value = true
    }
  }

  watch(key, reload, { immediate: true, flush: 'sync' })
  onScopeDispose(() => { sequence++ })
  return { raw, unreadable, reload }
}
