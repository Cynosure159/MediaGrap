<script setup lang="ts">
import type { Candidate, TVMetadata } from '@/api/types'

const props = defineProps<{
  local: TVMetadata
  items: Candidate[]
  lockedFields: string[]
  labels: Record<string, string>
}>()
const emit = defineEmits<{ close: [] }>()
</script>

<template>
  <div class="comparison-backdrop" role="presentation" @click.self="emit('close')">
    <section class="comparison-dialog" role="dialog" aria-modal="true" :aria-label="labels.tvCandidateComparison || 'Compare TV candidates'">
      <header class="comparison-header">
        <div>
          <p class="eyebrow">{{ labels.tvCandidateComparisonEyebrow || 'READ-ONLY COMPARISON' }}</p>
          <h2>{{ labels.tvCandidateComparison || 'Compare TV candidates' }}</h2>
        </div>
        <button class="btn btn-outline" type="button" @click="emit('close')">{{ labels.close || 'Close' }}</button>
      </header>
      <div class="comparison-local card">
        <div class="comparison-section-title">
          <strong>{{ labels.localMetadata || 'Local metadata' }}</strong>
          <span v-if="lockedFields.length" class="lock-summary">{{ labels.lockedFields || 'Locked fields' }} · {{ lockedFields.join(', ') }}</span>
          <span v-else class="lock-summary">{{ labels.noLockedFields || 'No locked fields' }}</span>
        </div>
        <dl class="comparison-grid">
          <div><dt>{{ labels.title || 'Title' }}</dt><dd>{{ local.title || '—' }}</dd></div>
          <div><dt>{{ labels.originalTitle || 'Original title' }}</dt><dd>{{ local.originalTitle || '—' }}</dd></div>
          <div><dt>{{ labels.year || 'Year' }}</dt><dd>{{ local.year ?? '—' }}</dd></div>
          <div><dt>{{ labels.network || 'Network' }}</dt><dd>{{ local.network || '—' }}</dd></div>
          <div class="comparison-wide"><dt>{{ labels.plotSummary || 'Overview' }}</dt><dd>{{ local.overview || '—' }}</dd></div>
        </dl>
      </div>
      <div class="comparison-provider">
        <div class="comparison-section-title"><strong>{{ labels.providerCandidates || 'Provider candidates' }}</strong><span>{{ items.length }}</span></div>
        <p v-if="!items.length" class="empty-copy">{{ labels.noCandidates || 'No candidates found.' }}</p>
        <ul v-else class="candidate-list">
          <li v-for="candidate in items" :key="candidate.id" class="candidate-row">
            <div class="candidate-main">
              <strong>{{ candidate.title }}</strong>
              <span v-if="candidate.originalTitle && candidate.originalTitle !== candidate.title">{{ candidate.originalTitle }}</span>
            </div>
            <div class="candidate-details">
              <span v-if="candidate.year">{{ candidate.year }}</span>
              <span v-if="candidate.id">TMDb {{ candidate.id }}</span>
            </div>
          </li>
        </ul>
      </div>
    </section>
  </div>
</template>

<style scoped>
.comparison-backdrop { position: fixed; inset: 0; z-index: 40; display: grid; place-items: center; padding: 18px; background: rgba(4, 8, 20, .78); }
.comparison-dialog { width: min(760px, 100%); max-height: min(760px, 92vh); overflow: auto; padding: 20px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-lg, 12px); background: var(--surface-container, #191f31); color: var(--on-surface, #dce1fb); box-shadow: 0 24px 80px rgba(0,0,0,.45); }
.comparison-header, .comparison-section-title { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.comparison-header { margin-bottom: 16px; }
.comparison-header h2 { margin: 3px 0 0; font-size: 20px; }
.eyebrow { margin: 0; color: var(--primary, #c0c1ff); font: 11px var(--font-mono, monospace); letter-spacing: .08em; }
.comparison-local, .comparison-provider { padding: 14px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-md, 8px); }
.comparison-provider { margin-top: 12px; }
.comparison-section-title { font-size: 13px; }
.lock-summary { color: var(--tertiary, #ffb95f); font-size: 11px; }
.comparison-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 18px; margin: 14px 0 0; }
.comparison-grid div { min-width: 0; }
.comparison-grid .comparison-wide { grid-column: 1 / -1; }
dt { color: var(--outline, #908fa0); font-size: 11px; text-transform: uppercase; letter-spacing: .05em; }
dd { margin: 3px 0 0; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; }
.candidate-list { display: grid; gap: 8px; margin: 12px 0 0; padding: 0; list-style: none; }
.candidate-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 11px; border: 1px solid var(--outline-variant, #2e3447); border-radius: 7px; }
.candidate-main { display: grid; gap: 3px; min-width: 0; }
.candidate-main span, .candidate-details { color: var(--outline, #908fa0); font-size: 12px; }
.candidate-details { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; font-family: var(--font-mono, monospace); }
.empty-copy { color: var(--outline, #908fa0); }
@media (max-width: 520px) { .comparison-backdrop { padding: 8px; } .comparison-dialog { padding: 14px; } .comparison-grid { grid-template-columns: 1fr; } .comparison-grid .comparison-wide { grid-column: auto; } .candidate-row { align-items: flex-start; flex-direction: column; } .candidate-details { justify-content: flex-start; } }
</style>
