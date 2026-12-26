<script setup lang="ts">
import { computed, onMounted, onUnmounted, shallowRef } from 'vue'
import AuditCenter from './AuditCenter.vue'
import JobCenter from './JobCenter.vue'
import ScanWorkPanel from './ScanWorkPanel.vue'
import SystemStatusPanel from './SystemStatusPanel.vue'
import { useOperations } from '@/composables/useOperations'
import { router } from '@/router'
import type { Job, ScanWorkItem } from '@/api/types'

const props = defineProps<{ csrfToken: string; labels: Record<string, string> }>()
const sections = ['jobCenter', 'auditCenter', 'systemStatus'] as const
const activeSection = shallowRef<typeof sections[number]>('jobCenter')
const actionError = shallowRef<string | null>(null)
const operations = useOperations(() => props.csrfToken)
const workContext = computed(() => {
  const query = router.currentRoute.value.query
  const scan = Number(query.scan)
  if (!Number.isSafeInteger(scan) || scan < 1) return null
  const source = Number(query.sourceId)
  const work = Number(query.work)
  return {
    scanId: scan,
    sourceId: Number.isSafeInteger(source) && source > 0 ? source : undefined,
    changeType: query.changeType ? String(query.changeType) : undefined,
    reason: query.reason ? String(query.reason) : undefined,
    selectedItemId: Number.isSafeInteger(work) && work > 0 ? work : undefined,
  }
})

async function runAction(action: () => Promise<void>) {
  actionError.value = null
  try {
    await action()
  } catch (caught) {
    actionError.value = caught instanceof Error ? caught.message : props.labels.operationFailed
  }
}

function openWorkItems(payload: { job: Job; changeType?: string }) {
  void router.push({ name: 'jobs', query: {
    scan: String(payload.job.id),
    ...(payload.job.sourceId ? { sourceId: String(payload.job.sourceId) } : {}),
    ...(payload.changeType ? { changeType: payload.changeType } : {}),
  } })
}

function updateWorkFilters(filters: { sourceId?: number; changeType?: string; reason?: string }) {
  const current = workContext.value
  if (!current) return
  void router.replace({ name: 'jobs', query: {
    scan: String(current.scanId),
    ...(filters.sourceId ? { sourceId: String(filters.sourceId) } : {}),
    ...(filters.changeType ? { changeType: filters.changeType } : {}),
    ...(filters.reason ? { reason: filters.reason } : {}),
  } })
}

function openWorkItem(item: ScanWorkItem) {
	if (item.missing || (!item.mediaItemId && !item.showId)) {
    void router.push({ name: 'jobs', query: {
      scan: String(item.scanId),
      ...(item.sourceId ? { sourceId: String(item.sourceId) } : {}),
      ...(item.changeType ? { changeType: item.changeType } : {}),
      ...(workContext.value?.reason ? { reason: workContext.value.reason } : {}),
      work: String(item.id),
    } })
    return
  }
  const tab = item.nextAction === 'inspect_nfo' || item.nextAction === 'write_nfo' ? 'nfo' : item.nextAction === 'review_write' ? 'files' : 'overview'
  const taskQuery = {
    todo: String(item.id),
    todoScan: String(item.scanId),
    todoSource: String(item.sourceId),
    todoChange: item.changeType,
    ...(workContext.value?.reason ? { todoReason: workContext.value.reason } : {}),
    tab,
  }
  if (item.showId) {
    const query: Record<string, string> = { show: String(item.showId), ...taskQuery }
    if (item.seasonNumber !== undefined) query.season = String(item.seasonNumber)
    if (item.episodeId) query.episode = String(item.episodeId)
    void router.push({ name: 'shows', query })
    return
  }
  if (item.mediaItemId) {
    void router.push({ name: 'movies', query: { movie: String(item.mediaItemId), ...taskQuery } })
    return
  }
  void router.push({ name: 'settings', query: { section: 'sources', source: String(item.sourceId), maintenance: 'missing' } })
}

let unmounted = false
onMounted(async () => {
  await operations.refreshAll()
  if (!unmounted) operations.connect()
})
onUnmounted(() => {
  unmounted = true
  operations.disconnect()
})
</script>

<template>
  <main class="operations-page">
    <!-- Top 40px Breadcrumb Toolbar matching Settings Console -->
    <header class="console-top-toolbar">
      <div class="toolbar-breadcrumb">
        <span class="crumb-root">{{ labels.operations || 'Operations' }}</span>
        <span class="crumb-sep">/</span>
        <span class="crumb-current">{{ labels[activeSection] }}</span>
      </div>

      <div class="toolbar-actions">
        <!-- Live SSE Status Pill -->
        <div class="stream-pill" :class="`stream-pill--${operations.streamState.value}`">
          <span class="stream-dot" :class="{ 'stream-dot--pulse': operations.streamState.value === 'connected' }"></span>
          <span class="stream-text">{{ labels[`stream_${operations.streamState.value}`] || operations.streamState.value }}</span>
        </div>

        <button
          type="button"
          class="btn btn-ghost btn-sm"
          :disabled="operations.isLoading.value"
          :title="labels.refresh || 'Refresh'"
          @click="operations.refreshAll"
        >
          <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14" :class="{ 'spin-slow': operations.isLoading.value }">
            <path d="M17.65 6.35C16.2 4.9 14.21 4 12 4c-4.42 0-7.99 3.58-7.99 8s3.57 8 7.99 8c3.73 0 6.84-2.55 7.73-6h-2.08c-.82 2.33-3.04 4-5.65 4-3.31 0-6-2.69-6-6s2.69-6 6-6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35z"/>
          </svg>
          <span>{{ labels.refresh || 'Refresh' }}</span>
        </button>
      </div>
    </header>

    <nav class="operations-sections" :aria-label="labels.operations">
      <button v-for="section in sections" :key="section" type="button" class="btn btn-ghost"
        :aria-pressed="activeSection === section" @click="activeSection = section">{{ labels[section] }}</button>
    </nav>

    <div class="operations-body-scroll">
      <div class="operations-container">
        <div v-if="operations.error.value || actionError" class="error-banner" role="alert">
          <span class="dot dot-err"></span>
          <span>{{ actionError || operations.error.value }}</span>
        </div>

        <div v-if="operations.isLoading.value && !operations.status.value" class="loading-state">
          <div class="loading-spinner"></div>
          <span>{{ labels.loading }}</span>
        </div>

        <div v-else :class="{ 'operations-grid': activeSection === 'jobCenter' }">
          <!-- Left: Job Center Pro with State Filter Tabs & Rich Cards -->
          <div v-show="activeSection === 'jobCenter'" class="grid-main-col">
            <JobCenter
              :jobs="operations.jobs.value"
              :labels="labels"
              :stream-state="operations.streamState.value"
              @cancel="runAction(() => operations.cancel($event))"
              @retry="runAction(() => operations.retry($event))"
              @work-items="openWorkItems"
            />
            <ScanWorkPanel
              v-if="workContext"
              :scan-id="workContext.scanId"
              :source-id="workContext.sourceId"
              :change-type="workContext.changeType"
              :reason="workContext.reason"
              :selected-item-id="workContext.selectedItemId"
              :csrf-token="props.csrfToken"
              :labels="labels"
              @update-filters="updateWorkFilters"
              @open="openWorkItem"
            />
          </div>

          <!-- Right: Audit Center & System Health Monitor -->
          <div class="grid-side-col">
            <SystemStatusPanel v-if="activeSection !== 'auditCenter'" :summary="activeSection === 'jobCenter'"
              :status="operations.status.value"
              :labels="labels"
              :testing-target="operations.testingTarget.value"
              @test="runAction(() => operations.testConnection($event))"
            />
            <AuditCenter v-show="activeSection === 'auditCenter'" :entries="operations.audits.value" :labels="labels" />
          </div>
        </div>
      </div>
    </div>
  </main>
</template>

<style scoped>
.operations-page {
  width: 100%;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--surface-base, #0c1324);
  overflow: hidden;
  box-sizing: border-box;
}

.console-top-toolbar {
  height: var(--toolbar-height, 40px);
  min-height: var(--toolbar-height, 40px);
  padding: 0 20px;
  background: var(--surface-container, #191f31);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  z-index: 10;
}

.toolbar-breadcrumb {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

.crumb-root {
  color: var(--outline, #908fa0);
}

.crumb-sep {
  color: var(--outline-variant, #2e3447);
}

.crumb-current {
  color: var(--on-surface, #dce1fb);
  font-weight: 600;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.stream-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  border-radius: 999px;
  background: var(--surface-container-high, #23293c);
  border: 1px solid var(--outline-variant, #2e3447);
  font-size: 11px;
  font-weight: 500;
  color: var(--on-surface-variant, #c7c4d7);
}

.stream-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--outline, #908fa0);
}

.stream-pill--connected .stream-dot {
  background: var(--secondary, #4edea3);
}

.stream-pill--connecting .stream-dot,
.stream-pill--reconnecting .stream-dot {
  background: var(--tertiary, #ffb95f);
}

.stream-dot--pulse {
  box-shadow: 0 0 0 0 rgba(78, 222, 163, 0.7);
  animation: pulse-green 2s infinite;
}

@keyframes pulse-green {
  0% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(78, 222, 163, 0.7); }
  70% { transform: scale(1); box-shadow: 0 0 0 5px rgba(78, 222, 163, 0); }
  100% { transform: scale(0.95); box-shadow: 0 0 0 0 rgba(78, 222, 163, 0); }
}

.spin-slow {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.operations-body-scroll {
  flex: 1;
  overflow-y: auto;
  overflow-x: hidden;
  -webkit-overflow-scrolling: touch;
  padding: 20px;
}

.operations-container {
  width: 100%;
  max-width: 1440px;
  margin: 0 auto;
}

.operations-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(340px, 0.9fr);
  gap: 20px;
  align-items: start;
}

.grid-main-col {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.grid-side-col {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.error-banner {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
  padding: 10px 14px;
  border-radius: var(--radius-sm, 0.25rem);
  background: rgba(244, 63, 94, 0.1);
  border: 1px solid rgba(244, 63, 94, 0.3);
  color: var(--error, #ffb4ab);
  font-size: 13px;
}

.loading-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 60px 0;
  color: var(--outline, #908fa0);
  font-size: 13px;
}

.loading-spinner {
  width: 24px;
  height: 24px;
  border: 2px solid var(--primary, #c0c1ff);
  border-top-color: transparent;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@media (max-width: 1024px) {
  .operations-grid {
    grid-template-columns: 1fr;
  }
}

.console-top-toolbar { background: var(--surface-container-low); }
.operations-grid { gap: clamp(12px, 1.5vw, 22px); }

@media (max-width: 768px) {
  .operations-body-scroll {
    padding: 14px;
  }
}

@media (max-width: 600px) {
  .console-top-toolbar { height: auto; flex-wrap: wrap; padding: 8px 12px; gap: 6px; }
  .operations-body-scroll { padding: 12px; }
}

 .operations-sections { display: flex; flex-wrap: wrap; gap: 4px; padding: 8px 14px; border-bottom: 1px solid var(--outline-variant); }
.operations-sections button[aria-pressed="true"] { color: var(--primary); background: color-mix(in srgb, var(--primary) 14%, transparent); }
</style>
