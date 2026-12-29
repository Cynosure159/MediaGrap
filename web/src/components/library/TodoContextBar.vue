<script setup lang="ts">
import { onBeforeUnmount, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import { loadAllScanWorkItems } from '@/composables/useScanWorkItems'
import { router } from '@/router'
import type { ScanWorkItem, ScanWorkStatus } from '@/api/types'

const props = defineProps<{
  workItemId: number
  scanId: number
  sourceId?: number | null
  changeType?: string
  reason?: string
  csrfToken: string
  labels: Record<string, string>
}>()

const item = shallowRef<ScanWorkItem | null>(null)
const busy = shallowRef(false)
const error = shallowRef<string | null>(null)
let disposed = false

function label(key: string, fallback: string): string {
  return props.labels[key] || fallback
}

function reasonLabel(reason: string): string {
  return label(`scanReason_${reason}`, reason.replaceAll('_', ' '))
}

async function load() {
  try {
    const result = await loadAllScanWorkItems({ scanId: props.scanId, sourceId: props.sourceId ?? undefined, changeType: props.changeType, reason: props.reason, status: 'all' })
    if (!disposed) item.value = result.items.find(candidate => candidate.id === props.workItemId) || null
  } catch (caught) {
    if (!disposed) error.value = caught instanceof Error ? caught.message : label('scanWorkLoadFailed', 'Unable to load this task result')
  }
}

function targetQuery(candidate: ScanWorkItem): { name: 'movies' | 'shows'; query: Record<string, string> } | null {
  const tab = candidate.nextAction === 'inspect_nfo' || candidate.nextAction === 'write_nfo' ? 'nfo' : candidate.nextAction === 'review_write' ? 'files' : 'overview'
  if (candidate.showId) {
    const query: Record<string, string> = { show: String(candidate.showId), todo: String(candidate.id), todoScan: String(candidate.scanId), todoSource: String(candidate.sourceId), todoChange: candidate.changeType, tab }
    if (props.reason) query.todoReason = props.reason
    if (candidate.seasonNumber !== undefined) query.season = String(candidate.seasonNumber)
    if (candidate.episodeId) query.episode = String(candidate.episodeId)
    return { name: 'shows', query }
  }
  if (candidate.mediaItemId) {
    const query: Record<string, string> = { movie: String(candidate.mediaItemId), todo: String(candidate.id), todoScan: String(candidate.scanId), todoSource: String(candidate.sourceId), todoChange: candidate.changeType, tab }
    if (props.reason) query.todoReason = props.reason
    return { name: 'movies', query }
  }
  return null
}

async function advance(status: ScanWorkStatus) {
  if (!item.value || busy.value) return
  busy.value = true
  error.value = null
  try {
    await api.updateScanWorkItem(props.csrfToken, item.value.id, status)
    if (status === 'completed' || status === 'snoozed' || status === 'ignored') {
      const next = await loadAllScanWorkItems({ scanId: props.scanId, sourceId: props.sourceId ?? undefined, changeType: props.changeType, reason: props.reason })
      const candidate = next.items[0]
      const target = candidate ? targetQuery(candidate) : null
      if (target) {
        await router.push(target)
      } else {
        await router.push({ name: 'jobs', query: {
          scan: String(props.scanId),
          ...(props.sourceId ? { sourceId: String(props.sourceId) } : {}),
          ...(props.changeType ? { changeType: props.changeType } : {}),
          ...(props.reason ? { reason: props.reason } : {}),
        } })
      }
    } else {
      await load()
    }
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : label('scanWorkUpdateFailed', 'Unable to update this task result')
  } finally {
    busy.value = false
  }
}

watch(() => [props.workItemId, props.scanId, props.sourceId, props.changeType, props.reason], load, { immediate: true })
onBeforeUnmount(() => { disposed = true })
</script>

<template>
  <aside class="todo-context-bar" aria-live="polite">
    <div v-if="error" class="todo-context-error" role="alert">{{ error }}</div>
    <template v-else-if="item">
      <div class="todo-context-summary">
        <span class="todo-context-eyebrow">{{ labels.scanWorkCurrent || 'CURRENT TASK' }}</span>
        <strong>{{ item.title || item.relativePath }}</strong>
        <span class="todo-context-reasons">
          <span v-for="reason in item.reasons" :key="reason" class="spec-pill">{{ reasonLabel(reason) }}</span>
        </span>
        <span class="todo-context-files font-code">{{ item.affectedFiles.join(' · ') }}</span>
      </div>
      <div class="todo-context-actions">
        <button type="button" class="btn btn-primary btn-sm" :disabled="busy" @click="advance('completed')">{{ labels.scanWorkDoneNext || 'Handled · Next item' }}</button>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="advance('snoozed')">{{ labels.scanWorkSnooze || 'Snooze' }}</button>
        <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="advance('ignored')">{{ labels.scanWorkIgnore || 'Ignore' }}</button>
      </div>
    </template>
    <span v-else class="todo-context-empty">{{ labels.scanWorkResolved || 'This task result is already resolved.' }}</span>
  </aside>
</template>

<style scoped>
.todo-context-bar { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 9px 14px; color: var(--on-surface); background: var(--surface-container); border-bottom: 1px solid var(--outline-variant); }
.todo-context-summary { display: grid; gap: 3px; min-width: 0; }
.todo-context-eyebrow { color: var(--primary); font: 700 10px/1 var(--font-data); letter-spacing: .08em; }
.todo-context-summary strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.todo-context-reasons { display: flex; flex-wrap: wrap; gap: 4px; }
.todo-context-files { color: var(--on-surface-variant); font-size: 10px; overflow-wrap: anywhere; }
.todo-context-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 5px; flex: none; }
.todo-context-error { color: var(--error); font-size: 12px; }
.todo-context-empty { color: var(--on-surface-variant); font-size: 12px; }
@media (max-width: 600px) { .todo-context-bar { align-items: stretch; flex-direction: column; padding: 8px 12px; } .todo-context-actions { justify-content: stretch; } .todo-context-actions button { flex: 1; min-height: 40px; } }
</style>
