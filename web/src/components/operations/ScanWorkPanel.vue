<script setup lang="ts">
import { onBeforeUnmount, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import { loadAllScanWorkItems } from '@/composables/useScanWorkItems'
import type { ScanWorkItem, ScanWorkStatus } from '@/api/types'

const props = defineProps<{
  scanId: number
  sourceId?: number
  changeType?: string
  reason?: string
  selectedItemId?: number
  csrfToken: string
  labels: Record<string, string>
}>()

const emit = defineEmits<{
  open: [item: ScanWorkItem]
  updateFilters: [filters: { sourceId?: number; changeType?: string; reason?: string }]
}>()

const items = shallowRef<ScanWorkItem[]>([])
const summary = shallowRef<api.ScanWorkSummary>({ actionable: 0, byReason: {}, byChangeType: {} })
const loading = shallowRef(false)
const error = shallowRef<string | null>(null)
const selectedItem = shallowRef<ScanWorkItem | null>(null)
const sourceInput = shallowRef(props.sourceId ? String(props.sourceId) : '')
let generation = 0
let controller: AbortController | undefined

function label(key: string, fallback: string): string {
  return props.labels[key] || fallback
}

function reasonLabel(reason: string): string {
  return label(`scanReason_${reason}`, reason.replaceAll('_', ' '))
}

function changeLabel(changeType: string): string {
  return label(`scanChange_${changeType}`, changeType)
}

function statusLabel(status: string): string {
  return label(`scanWorkStatus_${status}`, status)
}

function reloadFilters() {
  const sourceId = Number(sourceInput.value)
  emit('updateFilters', {
    sourceId: Number.isInteger(sourceId) && sourceId > 0 ? sourceId : undefined,
    changeType: props.changeType || undefined,
    reason: props.reason || undefined,
  })
}

async function load() {
  const current = ++generation
  controller?.abort()
  controller = new AbortController()
  loading.value = true
  error.value = null
  try {
    const result = await loadAllScanWorkItems({
      scanId: props.scanId,
      sourceId: props.sourceId,
      changeType: props.changeType,
      reason: props.reason,
    }, controller.signal)
    if (current !== generation) return
    items.value = result.items
    summary.value = result.summary
    selectedItem.value = props.selectedItemId
      ? await api.scanWorkItem(props.selectedItemId, controller.signal)
      : null
    if (current !== generation) return
  } catch (caught) {
    if (current === generation && !(caught instanceof DOMException && caught.name === 'AbortError')) {
      error.value = caught instanceof Error ? caught.message : label('scanWorkLoadFailed', 'Unable to load scan results')
    }
  } finally {
    if (current === generation) loading.value = false
  }
}

async function setStatus(item: ScanWorkItem, status: ScanWorkStatus) {
  try {
    await api.updateScanWorkItem(props.csrfToken, item.id, status)
    await load()
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : label('scanWorkUpdateFailed', 'Unable to update result')
  }
}

watch(() => [props.scanId, props.sourceId, props.changeType, props.reason, props.selectedItemId], load, { immediate: true })
watch(() => props.sourceId, value => { sourceInput.value = value ? String(value) : '' })
onBeforeUnmount(() => { generation++; controller?.abort() })
</script>

<template>
  <section class="scan-work-panel card" :aria-label="labels.scanWorkTitle || 'Scan results to review'">
    <header class="scan-work-header">
      <div>
        <p class="eyebrow">{{ labels.scanWorkEyebrow || 'SCAN RESULT' }}</p>
        <h3>{{ labels.scanWorkTitle || 'Review items from this scan' }}</h3>
      </div>
      <span class="scan-work-count font-code">{{ summary.actionable }}</span>
    </header>

    <div class="scan-work-filters" role="group" :aria-label="labels.scanWorkFilters || 'Result filters'">
      <label>
        <span>{{ labels.scanWorkSource || 'Source' }}</span>
        <input v-model="sourceInput" inputmode="numeric" type="number" min="1" :placeholder="labels.scanWorkSourceAny || 'Any source'" @change="reloadFilters" />
      </label>
      <label>
        <span>{{ labels.scanWorkChange || 'Change' }}</span>
        <select :value="changeType || ''" @change="emit('updateFilters', { sourceId: props.sourceId, changeType: ($event.target as HTMLSelectElement).value || undefined, reason: props.reason || undefined })">
          <option value="">{{ labels.scanWorkAllChanges || 'All changes' }}</option>
          <option v-for="value in ['added', 'restored', 'missing', 'updated']" :key="value" :value="value">{{ changeLabel(value) }}</option>
        </select>
      </label>
      <label>
        <span>{{ labels.scanWorkReason || 'Reason' }}</span>
        <select :value="reason || ''" @change="emit('updateFilters', { sourceId: props.sourceId, changeType: props.changeType || undefined, reason: ($event.target as HTMLSelectElement).value || undefined })">
          <option value="">{{ labels.scanWorkAllReasons || 'All reasons' }}</option>
          <option v-for="value in ['unmatched', 'nfo_missing', 'nfo_invalid', 'write_needs_review', 'missing']" :key="value" :value="value">{{ reasonLabel(value) }}</option>
        </select>
      </label>
    </div>

    <article v-if="selectedItem?.missing" class="scan-work-missing-detail" :aria-label="labels.scanWorkMissingDetail || 'Missing item details'">
      <p class="eyebrow">{{ labels.scanWorkMissingEyebrow || 'MISSING MEDIA' }}</p>
      <h4>{{ selectedItem.title || selectedItem.relativePath }}</h4>
      <p class="scan-work-path font-code">{{ selectedItem.relativePath || labels.scanWorkMissingPath || 'Path unavailable' }}</p>
      <p>
        {{ labels.scanWorkMissingScope || 'Scope' }} · {{ selectedItem.mediaKind || 'media' }} / {{ selectedItem.scope || 'item' }}
        <template v-if="selectedItem.seasonNumber !== undefined"> · {{ labels.scanWorkSeason || 'Season' }} {{ selectedItem.seasonNumber }}</template>
      </p>
      <p class="scan-work-files font-code">{{ labels.scanWorkFiles || 'Files' }} · {{ selectedItem.affectedFiles.join(' · ') || labels.scanWorkMissingFiles || 'No indexed sidecars' }}</p>
      <p class="scan-work-next">{{ labels.scanWorkNext || 'Next' }} · {{ label(`scanAction_${selectedItem.nextAction}`, selectedItem.nextAction) }}</p>
    </article>

    <p v-if="error" class="scan-work-error" role="alert">{{ error }}</p>
    <p v-else-if="loading" class="scan-work-empty">{{ labels.loading || 'Loading…' }}</p>
    <p v-else-if="!items.length" class="scan-work-empty">{{ labels.scanWorkEmpty || 'No items need attention.' }}</p>
    <div v-else class="scan-work-list">
      <article v-for="item in items" :key="item.id" class="scan-work-row">
        <button type="button" class="scan-work-open" @click="emit('open', item)">
          <span class="scan-work-row-head">
            <strong>{{ item.title || item.relativePath }}</strong>
            <span class="scan-work-change font-code">{{ changeLabel(item.changeType) }}</span>
          </span>
          <span class="scan-work-path font-code">{{ item.relativePath || labels.scanWorkMissingPath }}</span>
          <span class="scan-work-reasons">
            <span v-for="reasonCode in item.reasons" :key="reasonCode" class="spec-pill">{{ reasonLabel(reasonCode) }}</span>
          </span>
          <span class="scan-work-files font-code">{{ labels.scanWorkFiles || 'Files' }} · {{ item.affectedFiles.join(' · ') }}</span>
          <span class="scan-work-next">{{ labels.scanWorkNext || 'Next' }} · {{ label(`scanAction_${item.nextAction}`, item.nextAction) }}</span>
        </button>
        <div class="scan-work-actions">
          <span class="scan-work-status" :class="`scan-work-status--${item.status}`">{{ statusLabel(item.status) }}</span>
          <button type="button" class="btn btn-ghost btn-xs" @click="setStatus(item, 'snoozed')">{{ labels.scanWorkSnooze || 'Snooze' }}</button>
          <button type="button" class="btn btn-ghost btn-xs" @click="setStatus(item, 'ignored')">{{ labels.scanWorkIgnore || 'Ignore' }}</button>
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.scan-work-panel { overflow: hidden; }
.scan-work-header { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 16px 18px; border-bottom: 1px solid var(--outline-variant); }
.scan-work-header h3 { margin: 3px 0 0; font-size: 15px; }
.eyebrow { margin: 0; color: var(--primary); font: 700 10px/1 var(--font-data); letter-spacing: .08em; }
.scan-work-count { min-width: 30px; padding: 4px 9px; border-radius: 999px; background: var(--surface-container-high); text-align: center; }
.scan-work-filters { display: flex; flex-wrap: wrap; gap: 10px; padding: 12px 18px; border-bottom: 1px solid var(--outline-variant); }
.scan-work-filters label { display: grid; gap: 4px; min-width: 120px; color: var(--on-surface-variant); font-size: 11px; }
.scan-work-filters input, .scan-work-filters select { min-height: 32px; padding: 4px 8px; color: var(--on-surface); background: var(--surface-container-high); border: 1px solid var(--outline-variant); border-radius: 4px; }
.scan-work-list { display: grid; }
.scan-work-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 10px; padding: 12px 18px; border-bottom: 1px solid var(--outline-variant); }
.scan-work-open { display: grid; gap: 4px; min-width: 0; padding: 0; color: inherit; text-align: left; background: transparent; border: 0; cursor: pointer; }
.scan-work-row-head { display: flex; align-items: baseline; gap: 8px; min-width: 0; }
.scan-work-row-head strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.scan-work-change { color: var(--primary); font-size: 10px; }
.scan-work-path, .scan-work-files { color: var(--on-surface-variant); font-size: 10px; overflow-wrap: anywhere; }
.scan-work-reasons { display: flex; flex-wrap: wrap; gap: 4px; }
.scan-work-next { color: var(--tertiary); font-size: 11px; }
.scan-work-actions { display: flex; align-items: center; gap: 5px; align-self: start; }
.scan-work-status { padding: 2px 6px; color: var(--on-surface-variant); background: var(--surface-container-high); border-radius: 4px; font-size: 10px; }
.scan-work-status--failed, .scan-work-status--needs_review { color: var(--error); }
.scan-work-empty, .scan-work-error { margin: 0; padding: 28px 18px; color: var(--on-surface-variant); font-size: 12px; }
.scan-work-error { color: var(--error); }
.scan-work-missing-detail { margin: 14px 18px; padding: 12px 14px; color: var(--on-surface-variant); background: var(--surface-container-high); border: 1px solid var(--outline-variant); border-radius: 6px; font-size: 12px; }
.scan-work-missing-detail h4 { margin: 4px 0; color: var(--on-surface); font-size: 14px; }
.scan-work-missing-detail p { margin: 5px 0; }
@media (max-width: 600px) {
  .scan-work-row { grid-template-columns: 1fr; padding: 12px 14px; }
  .scan-work-actions { justify-content: flex-end; }
  .scan-work-filters { padding: 10px 14px; }
}
</style>
