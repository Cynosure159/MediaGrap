<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import type { TVJobResult, TVJobSummary, TVJobTargetStatus } from '@/api/types'
const props = defineProps<{
  scopeKey: string
  history: TVJobSummary[]
  result: TVJobResult | null
  verified: boolean
  busy: boolean
  loading: boolean
  canStart: boolean
  canRetry: boolean
  error: string | null
  mutationUncertain: boolean
  labels: Record<string, string>
}>()
const emit = defineEmits<{ start: []; retry: []; cancel: []; refresh: []; select: [id: number] }>()
const confirming = shallowRef(false)
const page = shallowRef(0)
const statuses: TVJobTargetStatus[] = ['pending', 'running', 'succeeded', 'failed', 'needs_review']
const targets = computed(() => props.result?.targets.slice(page.value * 50, (page.value + 1) * 50) ?? [])
const active = computed(() => !!props.result && ['queued', 'running'].includes(props.result.job.state))
watch(() => props.scopeKey, () => { confirming.value = false; page.value = 0 })
watch(() => props.result?.job.id, () => { page.value = 0 })
function start() { confirming.value = false; emit('start') }
</script>

<template>
  <section class="season-job card" :aria-label="labels.tvJobTitle">
    <h3>{{ labels.tvJobTitle }}</h3>
    <p>{{ labels.tvJobDisclosure }}</p>
    <div class="actions">
      <button class="btn btn-outline" type="button" :disabled="!canStart" @click="confirming = !confirming">{{ labels.tvJobStart }}</button>
      <button class="btn btn-ghost" type="button" :disabled="loading || busy" @click="emit('refresh')">{{ labels.tvJobRefresh }}</button>
    </div>
    <div v-if="confirming" class="confirmation" role="group" :aria-label="labels.tvJobConfirm">
      <p>{{ labels.tvJobConfirm }}</p>
      <button class="btn btn-primary" type="button" :disabled="!canStart" @click="start">{{ labels.tvJobConfirmWrite }}</button>
      <button class="btn btn-ghost" type="button" @click="confirming = false">{{ labels.cancel }}</button>
    </div>
    <p v-if="!verified" role="status">{{ labels.tvJobUnverified }}</p>
    <p v-if="mutationUncertain" role="alert">{{ labels.tvJobMutationUncertain }}</p>
    <p v-if="error" role="alert">{{ labels.tvJobRequestFailed }} {{ error }}</p>
    <label v-if="history.length" class="history-select">
      {{ labels.tvJobHistory }}
      <select :value="result?.job.id ?? ''" :disabled="busy" @change="emit('select', Number(($event.target as HTMLSelectElement).value))">
        <option v-for="item in history" :key="item.job.id" :value="item.job.id">#{{ item.job.id }} · {{ labels[`jobState_${item.job.state}`] || item.job.state }}</option>
      </select>
    </label>
    <p v-else-if="verified">{{ labels.tvJobEmpty }}</p>
    <template v-if="result">
      <p role="status">#{{ result.job.id }} · {{ labels[`jobState_${result.job.state}`] || result.job.state }} · {{ result.job.progressCurrent }}/{{ result.job.progressTotal }} · {{ labels.tvJobAttempt }} {{ result.job.retryCount ?? 0 }}/2</p>
      <p>{{ labels.tvJobProgressNote }}</p>
      <p v-if="result.job.errorMessage">{{ result.job.errorMessage }}</p>
      <div class="counts"><span v-for="status in statuses" :key="status">{{ labels[`tvTarget_${status}`] }}: {{ result.counts[status] }}</span></div>
      <p v-if="result.needsReview" class="review-warning" role="alert">{{ labels.tvJobNeedsReview }}</p>
      <div class="actions">
        <button v-if="active" class="btn btn-outline" type="button" :disabled="busy || !verified" @click="emit('cancel')">{{ labels.tvJobCancel }}</button>
        <button v-if="result.retryEligible" class="btn btn-outline" type="button" :disabled="!canRetry" @click="emit('retry')">{{ labels.tvJobRetry }}</button>
      </div>
      <p>{{ labels.tvJobRetryNote }}</p>
      <details>
        <summary>{{ labels.tvJobTargets }} ({{ result.targets.length }})</summary>
        <ul class="targets">
          <li v-for="target in targets" :key="target.id">
            <code>{{ target.targetPath }}</code>
            <span>{{ labels[`tvTarget_${target.status}`] }}</span>
            <span v-if="target.metadataSaved">{{ labels.tvJobMetadataSaved }}</span>
            <span>{{ target.nfoWritten ? labels.tvJobNfoWritten : labels.tvJobNfoUnconfirmed }}</span>
            <span v-if="target.metadataSaved && !target.nfoWritten">{{ labels.tvJobPartial }}</span>
            <code v-if="target.errorMessage">{{ target.errorMessage }}</code>
          </li>
        </ul>
        <div v-if="result.targets.length > 50" class="actions">
          <button class="btn btn-ghost" type="button" :disabled="page === 0" @click="page--">{{ labels.tvJobPrevious }}</button>
          <span>{{ page + 1 }}/{{ Math.ceil(result.targets.length / 50) }}</span>
          <button class="btn btn-ghost" type="button" :disabled="(page + 1) * 50 >= result.targets.length" @click="page++">{{ labels.tvJobNext }}</button>
        </div>
      </details>
    </template>
  </section>
</template>

<style scoped>
.season-job { position: relative; z-index: 1; margin-bottom: 16px; padding: 16px; font-size: 12px; overflow-wrap: anywhere; }
h3 { margin: 0; font-size: 14px; }
p { line-height: 1.5; }
.actions, .counts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.counts { margin-block: 12px; }
.history-select { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 12px; }
select { max-width: 100%; background: var(--surface-container-high); color: var(--on-surface); }
.review-warning { color: var(--error); }
.targets { padding-left: 20px; }
.targets li { display: flex; flex-direction: column; gap: 4px; padding-block: 8px; border-bottom: 1px solid var(--outline-variant); }
code { font-family: var(--font-mono, 'JetBrains Mono', monospace); }
summary { cursor: pointer; padding-block: 12px; }
@media (max-width: 700px) { button, select { min-height: 44px; } }
</style>
