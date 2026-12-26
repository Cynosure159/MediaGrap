<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef } from 'vue'
import * as api from '@/api/library'
import type { TVBatchJobResult, TVBatchPlan } from '@/api/types'

const props = defineProps<{ showId: number; csrfToken: string; labels: Record<string, string> }>()
const emit = defineEmits<{ close: [] }>()
const plan = shallowRef<TVBatchPlan | null>(null)
const result = shallowRef<TVBatchJobResult | null>(null)
const selected = shallowRef<number[]>([])
const busy = shallowRef(false)
const error = shallowRef('')
let pollTimer: ReturnType<typeof setInterval> | undefined

const executableTargets = computed(() => plan.value?.targets.filter(target => target.status === 'executable') ?? [])
const selectedCount = computed(() => selected.value.length)

function toggleTarget(id: number) {
  selected.value = selected.value.includes(id) ? selected.value.filter(item => item !== id) : [...selected.value, id]
}

async function preview() {
  busy.value = true
  error.value = ''
  try {
    plan.value = await api.previewTVBatch(props.csrfToken, [{ showId: props.showId, scope: 'show', nfo: true, artworkKinds: ['poster', 'fanart'] }])
    selected.value = executableTargets.value.map(target => target.id)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to preview TV batch'
  } finally { busy.value = false }
}

async function enqueue() {
  if (!plan.value || !selected.value.length) return
  busy.value = true
  error.value = ''
  try {
    result.value = await api.enqueueTVBatch(props.csrfToken, plan.value.id, selected.value)
    pollTimer = setInterval(refresh, 1200)
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : 'Unable to enqueue TV batch'
  } finally { busy.value = false }
}

async function refresh() {
  if (!result.value) return
  try {
    result.value = await api.tvBatchJob(result.value.job.id)
    if (!['queued', 'running'].includes(result.value.job.state)) stopPolling()
  } catch { /* the last persisted result remains visible */ }
}

function stopPolling() {
  if (pollTimer) clearInterval(pollTimer)
  pollTimer = undefined
}

async function cancel() {
  if (!result.value) return
  busy.value = true
  try { await api.cancelJob(props.csrfToken, result.value.job.id); await refresh() } catch (caught) { error.value = caught instanceof Error ? caught.message : 'Unable to cancel TV batch' } finally { busy.value = false }
}

async function retry() {
  if (!result.value) return
  busy.value = true
  try { result.value = await api.retryTVBatch(props.csrfToken, result.value.job.id); pollTimer = setInterval(refresh, 1200) } catch (caught) { error.value = caught instanceof Error ? caught.message : 'Unable to retry TV batch' } finally { busy.value = false }
}

onBeforeUnmount(stopPolling)
preview()
</script>

<template>
  <div class="batch-backdrop" role="presentation" @click.self="emit('close')">
    <section class="batch-dialog" role="dialog" aria-modal="true" :aria-label="labels.tvBatchTitle || 'TV batch fill'">
      <header class="batch-header"><div><p class="eyebrow">{{ labels.tvBatchEyebrow || 'MISSING-ONLY FILL' }}</p><h2>{{ labels.tvBatchTitle || 'TV batch fill' }}</h2></div><button class="btn btn-outline" type="button" @click="emit('close')">{{ labels.close || 'Close' }}</button></header>
      <p v-if="error" class="batch-error" role="alert">{{ error }}</p>
      <div v-if="busy && !plan" class="batch-loading">{{ labels.loading || 'Loading…' }}</div>
      <template v-if="plan && !result">
        <div class="batch-summary"><span>{{ labels.batchExecutable || 'Executable' }} <strong>{{ plan.executable }}</strong></span><span>{{ labels.batchConflicts || 'Conflicts' }} <strong>{{ plan.conflicts }}</strong></span><span>{{ labels.batchMissingOnly || 'Existing regular files are omitted.' }}</span></div>
        <ul class="batch-targets"><li v-for="target in plan.targets" :key="target.id" :class="['batch-target', `batch-target--${target.status}`]"><label v-if="target.status === 'executable'"><input type="checkbox" :checked="selected.includes(target.id)" @change="toggleTarget(target.id)"><span>{{ target.targetPath }}</span></label><span v-else>{{ target.targetPath }} · {{ target.conflictCode || target.status }}</span></li></ul>
        <button class="btn btn-primary" type="button" :disabled="busy || !selectedCount" @click="enqueue">{{ labels.batchConfirm || 'Queue selected targets' }} ({{ selectedCount }})</button>
      </template>
      <template v-if="result">
        <div class="batch-summary"><span>{{ labels.batchStatus || 'Status' }} <strong>{{ result.job.state }}</strong></span><span>{{ labels.batchSucceeded || 'Succeeded' }} <strong>{{ result.counts.succeeded || 0 }}</strong></span><span>{{ labels.batchNeedsReview || 'Needs review' }} <strong>{{ result.counts.needs_review || 0 }}</strong></span></div>
        <ul class="batch-targets"><li v-for="target in result.targets" :key="target.id" :class="['batch-target', `batch-target--${target.status}`]">{{ target.targetPath }} · {{ target.status }}<a v-if="target.reviewUrl" :href="target.reviewUrl">{{ labels.batchReview || 'Review' }}</a></li></ul>
        <div class="batch-actions"><button v-if="['queued', 'running'].includes(result.job.state)" class="btn btn-outline" type="button" :disabled="busy" @click="cancel">{{ labels.tvJobCancel || 'Cancel remaining work' }}</button><button v-if="result.retryEligible" class="btn btn-outline" type="button" :disabled="busy" @click="retry">{{ labels.tvJobRetry || 'Retry failed targets' }}</button><button class="btn btn-outline" type="button" :disabled="busy" @click="refresh">{{ labels.tvJobRefresh || 'Refresh task status' }}</button></div>
      </template>
    </section>
  </div>
</template>

<style scoped>
.batch-backdrop { position: fixed; inset: 0; z-index: 40; display: grid; place-items: center; padding: 18px; background: rgba(4, 8, 20, .78); }
.batch-dialog { width: min(700px, 100%); max-height: 92vh; overflow: auto; padding: 20px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-lg, 12px); background: var(--surface-container, #191f31); color: var(--on-surface, #dce1fb); }
.batch-header, .batch-summary, .batch-actions { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }.batch-header { margin-bottom: 16px; }.batch-header h2 { margin: 3px 0 0; font-size: 20px; }.eyebrow { margin: 0; color: var(--primary, #c0c1ff); font: 11px var(--font-mono, monospace); letter-spacing: .08em; }.batch-summary { margin-bottom: 12px; color: var(--outline, #908fa0); font-size: 12px; }.batch-summary strong { color: var(--on-surface, #dce1fb); }.batch-targets { display: grid; gap: 6px; margin: 0 0 16px; padding: 0; list-style: none; }.batch-target { padding: 9px 10px; border: 1px solid var(--outline-variant, #2e3447); border-radius: 6px; font: 12px var(--font-mono, monospace); overflow-wrap: anywhere; }.batch-target label { display: flex; align-items: center; gap: 8px; }.batch-target--conflict { color: #ffb4ab; }.batch-target--succeeded { color: #9ce9bd; }.batch-target--needs_review { color: #ffd580; }.batch-target a { margin-left: 10px; color: var(--primary, #c0c1ff); }.batch-error { padding: 8px 10px; color: #ffb4ab; background: rgba(255, 77, 79, .12); }.batch-loading { color: var(--outline, #908fa0); }
@media (max-width: 520px) { .batch-backdrop { padding: 8px; }.batch-dialog { padding: 14px; } }
</style>
