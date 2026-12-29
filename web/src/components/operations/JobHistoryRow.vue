<script setup lang="ts">
import { computed } from 'vue'
import type { Job } from '@/api/types'
const props = defineProps<{ job: Job; labels: Record<string, string> }>()
const emit = defineEmits<{ retry: [id: number]; workItems: [payload: { job: Job; changeType?: string }] }>()
const recovery = computed(() => {
  if (!['failed', 'cancelled', 'interrupted'].includes(props.job.state)) return null
  if (props.job.kind === 'tv_season_scrape') return null
  if (props.job.kind === 'automation_task') return 'retryScopedTask'
  if (props.job.kind === 'rename_execute') return 'reviewRenamePlan'
  if (props.job.kind === 'automation_apply') return 'reviewNewPlan'
  return 'retry'
})
function jobLabel(kind = ''): string {
  return props.labels[`jobKind_${kind}`] || kind.replaceAll('_', ' ')
}

function scanCount(key: 'scanAdded' | 'scanRestored' | 'scanMissing'): number {
  return props.job[key] ?? 0
}
</script>

<template>
  <article class="history-row">
    <span class="state-indicator" :class="`state-indicator--${job.state}`"></span>

    <div class="history-info">
      <div class="history-head">
        <span class="history-kind">{{ jobLabel(job.kind) }}</span>
        <span class="history-id font-code">#{{ job.id }}</span>
      </div>
      <p class="history-desc" :class="{ 'history-desc--err': !!job.errorMessage }">
        {{ job.errorMessage || job.message || '—' }}
      </p>
      <div v-if="job.kind === 'scan' && job.scanAdded != null" class="scan-result-links">
        <button v-if="scanCount('scanAdded')" type="button" class="scan-result-link" @click="emit('workItems', { job, changeType: 'added' })">{{ labels.scanAdded }} {{ scanCount('scanAdded') }}</button>
        <button v-if="scanCount('scanRestored')" type="button" class="scan-result-link" @click="emit('workItems', { job, changeType: 'restored' })">{{ labels.scanRestored }} {{ scanCount('scanRestored') }}</button>
        <button v-if="scanCount('scanMissing')" type="button" class="scan-result-link" @click="emit('workItems', { job, changeType: 'missing' })">{{ labels.scanMissing }} {{ scanCount('scanMissing') }}</button>
      </div>
      <p v-if="recovery && recovery !== 'retry'" class="recovery-hint">{{ labels[recovery] }}</p>
    </div>

    <div class="history-status-group">
      <span v-if="job.kind === 'tv_season_scrape'" class="tv-job-hint">{{ labels.tvJobSeasonHint }}</span>
      <span class="history-state-pill font-code" :class="`state-pill--${job.state}`">
        {{ labels[`jobState_${job.state}`] || job.state }}
      </span>
      <button
        v-if="recovery === 'retry'"
        class="btn btn-ghost btn-xs btn-retry"
        type="button"
        @click="emit('retry', job.id)"
      >
        <svg viewBox="0 0 24 24" fill="currentColor" width="12" height="12">
          <path d="M17.65 6.35C16.2 4.9 14.21 4 12 4c-4.42 0-7.99 3.58-7.99 8s3.57 8 7.99 8c3.73 0 6.84-2.55 7.73-6h-2.08c-.82 2.33-3.04 4-5.65 4-3.31 0-6-2.69-6-6s2.69-6 6-6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35z"/>
        </svg>
        <span>{{ labels.retryJob || 'Retry' }}</span>
      </button>
    </div>
  </article>
</template>

<style scoped>
.history-row {
  display: grid;
  grid-template-columns: 8px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 12px 20px;
  border-bottom: 1px solid var(--outline-variant, #2e3447);
  transition: background 0.12s ease;
}

.history-row:hover {
  background: var(--surface-container-high, #23293c);
}

.state-indicator {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--outline, #908fa0);
}

.state-indicator--succeeded {
  background: var(--secondary, #4edea3);
  box-shadow: 0 0 6px rgba(78, 222, 163, 0.4);
}

.state-indicator--failed {
  background: var(--error, #ffb4ab);
  box-shadow: 0 0 6px rgba(255, 180, 171, 0.4);
}

.state-indicator--cancelled,
.state-indicator--interrupted {
  background: var(--tertiary, #ffb95f);
}

.history-info {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.history-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
}

.history-kind {
  font-size: 13px;
  font-weight: 600;
  color: var(--on-surface, #dce1fb);
}

.history-id {
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.history-desc {
  margin: 0;
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.recovery-hint {
  margin: 4px 0 0;
  font-size: 0.8rem;
}
.scan-result-links { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
.scan-result-link { padding: 2px 6px; color: var(--primary, #c0c1ff); background: var(--surface-container-high, #23293c); border: 1px solid var(--outline-variant, #2e3447); border-radius: 4px; font-size: 10px; cursor: pointer; }
.scan-result-link:hover { background: color-mix(in srgb, var(--primary) 14%, transparent); }
.history-desc--err {
  color: var(--error, #ffb4ab);
}

.history-status-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tv-job-hint {
  max-width: 180px;
  font-size: 11px;
  overflow-wrap: anywhere;
  color: var(--on-surface-variant);
}

.history-state-pill {
  font-size: 10px;
  padding: 2px 6px;
  border-radius: 4px;
  background: var(--surface-container-high, #23293c);
  color: var(--outline, #908fa0);
  text-transform: uppercase;
}

.state-pill--succeeded {
  color: var(--secondary, #4edea3);
  background: rgba(78, 222, 163, 0.1);
}

.state-pill--failed {
  color: var(--error, #ffb4ab);
  background: rgba(255, 180, 171, 0.1);
}

.btn-retry {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--primary, #c0c1ff);
  font-size: 11px;
  padding: 3px 7px;
}

@media (max-width: 600px) {
  .history-row { padding: 10px 14px; grid-template-columns: 8px minmax(0, 1fr); }
  .history-status-group { grid-column: 2; margin-top: 4px; }
}
</style>
