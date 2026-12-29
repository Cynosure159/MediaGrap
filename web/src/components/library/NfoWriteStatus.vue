<script setup lang="ts">
import { computed } from 'vue'
import { canRetryNfo, nfoComplete } from '@/composables/useNfoWrite'
import type { NfoResult, NfoWriteOutcome } from '@/api/types'

const props = defineProps<{
  outcome: NfoWriteOutcome
  labels: Record<string, string>
  disabled: boolean
  title?: string
}>()
const emit = defineEmits<{ retry: [item: NfoResult]; retryIndex: [item: NfoResult]; dismiss: [] }>()
const files = computed(() => props.outcome.results ?? [])
const complete = computed(() => nfoComplete(props.outcome))
const indexPending = computed(() => props.outcome.indexState === 'pending' || files.value.some(item => item.indexState === 'pending'))
const indexUpdated = computed(() => props.outcome.nfoWritten && !indexPending.value)
const needsReview = computed(() => Boolean(props.outcome.auditFailed || !props.outcome.nfoWritten || files.value.some(item => item.state === 'needs_review' || item.state === 'conflicted')))

function status(item: NfoResult) {
  if (item.indexState === 'pending' && item.nfoWritten) return props.labels.nfoIndexPending
  if (item.state === 'applied') return props.labels.nfoWritten
  if (item.state === 'needs_review') return props.labels.nfo_needs_review
  if (item.state === 'conflicted') return props.labels.nfo_stale
  return props.labels.nfoNotWritten
}
</script>

<template>
  <section class="write-status" :class="{ complete }" :role="complete ? 'status' : 'alert'">
    <div class="summary">
      <strong v-if="title">{{ title }}</strong>
      <span>{{ outcome.metadataSaved ? labels.nfoLibrarySaved : labels.nfoLibraryNotSaved }}</span>
      <span>{{ outcome.nfoWritten ? labels.nfoWritten : labels.nfoIncomplete }}</span>
      <span v-if="indexUpdated">{{ labels.nfoIndexUpdated }}</span>
      <span v-else-if="indexPending">{{ labels.nfoIndexPending }}</span>
      <span v-if="needsReview">{{ labels.nfoNeedsManualReview }}</span>
      <button type="button" class="btn btn-ghost btn-icon" :aria-label="labels.nfoDismiss" @click="emit('dismiss')">×</button>
    </div>
    <p v-if="outcome.auditFailed">{{ labels.nfo_audit_failed }}</p>
    <p v-if="!outcome.nfoWritten && !files.length">{{ labels.nfo_needs_review }}</p>
    <details v-if="files.length" :open="!complete">
      <summary>{{ labels.nfoFileResults.replace('{count}', String(files.length)) }}</summary>
      <ul>
        <li v-for="item in files" :key="item.planId" :class="{ complete: item.state === 'applied' && item.indexState !== 'pending' }">
          <code><template v-if="item.seasonNumber != null">S{{ String(item.seasonNumber).padStart(2, '0') }} · </template>{{ item.targetPath }}</code>
          <span>{{ status(item) }}</span>
          <button v-if="item.indexState === 'pending' && item.nfoWritten" class="btn btn-outline" type="button"
            :disabled="disabled" @click="emit('retryIndex', item)">{{ labels.nfoRetryIndex }}</button>
          <button v-if="canRetryNfo(item)" class="btn btn-outline" type="button"
            :disabled="disabled" @click="emit('retry', item)">{{ labels.nfoRetryWrite }}</button>
        </li>
      </ul>
    </details>
  </section>
</template>

<style scoped>
.write-status {
  flex: none;
  max-height: 30dvh;
  overflow: auto;
  padding: .3rem 1rem;
  color: var(--warning);
  background: var(--surface-container);
  border-bottom: 1px solid var(--border-subtle);
  font-size: .8125rem;
  overflow-wrap: anywhere;
}
summary { cursor: pointer; padding-block: .25rem; }
.complete { color: var(--success); }
.summary, li { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; }
.summary button { margin-left: auto; }
ul, p { padding: 0; margin: .2rem 0; }
li { padding: .4rem 0; }
code { color: var(--text-primary); font-family: var(--font-data); }
@media (max-width: 760px) {
  button { min-width: 44px; min-height: 44px; }
}
</style>
