<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import { movieRenameDefault, tvRenameDefault, useRenamePattern } from '@/composables/useRenamePattern'
import { useRenamePlan, type RenameOptions } from '@/composables/useRenamePlan'

const props = defineProps<RenameOptions & { scopeLabel: string }>()
const movie = props.target.kind === 'movie'
const { pattern, selectedPreset } = useRenamePattern(movie ? 'movie' : 'tv')
const { plan, job, previewing, submitting, submitted, checking, retryingIndex, busy, canExecute, error, statusUnavailable, preview, execute, retryIndex, clear, refreshStatus } =
  useRenamePlan(props, () => pattern.value)
const collapsed = shallowRef(false)
watch(plan, () => { collapsed.value = false })

const tokens = movie
  ? ['title', 'originalTitle', 'year', 'resolution', 'videoCodec', 'audioCodec']
  : ['showTitle', 'originalTitle', 'seasonNumber', 'seasonNumberPad', 'episodeNumber', 'episodeNumberPad', 'episodeTitle', 'year', 'resolution', 'videoCodec', 'audioCodec']

const presets: [string, string, string][] = movie ? [
  ['kodi', 'presetKodi', movieRenameDefault],
  ['plex', 'presetPlex', movieRenameDefault],
] : [
  ['kodiTitle', 'presetKodiTVWithTitle', tvRenameDefault],
  ['kodi', 'presetKodiTV', '${showTitle}/Season ${seasonNumber}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad}'],
  ['plex', 'presetPlexTV', '${showTitle}/Season ${seasonNumberPad}/${showTitle} - s${seasonNumberPad}e${episodeNumberPad} - ${episodeTitle}'],
  ['jellyfin', 'presetJellyfinTV', '${showTitle}/Season ${seasonNumberPad}/${showTitle} S${seasonNumberPad}E${episodeNumberPad} ${episodeTitle}'],
  ['flat', 'presetFlatTV', '${showTitle}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle}'],
]

function choosePreset() {
  const preset = presets.find(([name]) => name === selectedPreset.value)
  if (preset) pattern.value = preset[2]
}

function appendToken(name: string) {
  pattern.value += '${' + name + '}'
  selectedPreset.value = 'custom'
}

const fileCount = computed(() => plan.value?.items.filter(item => item.kind !== 'directory').length ?? 0)
const movedWithDirectory = computed(() => plan.value?.items.filter(item => item.operation === 'move_with_dir' && item.kind !== 'directory').length ?? 0)
const blocked = computed(() => !!plan.value?.hasConflicts || plan.value?.state === 'conflicted')
const canRefresh = computed(() => submitted.value && !submitting.value && (
  statusUnavailable.value || plan.value?.state === 'needs_review' ||
  (plan.value?.state === 'previewed' && (!job.value || job.value.state === 'cancelled'))
))
const summary = computed(() => {
  if (statusUnavailable.value) return props.labels.renameStatusUnavailable
  if (submitted.value) {
    if (submitting.value) return props.labels.loading
    const state = plan.value?.state
    if (state === 'needs_review' || state === 'partial') return props.labels.rename_needs_review
    if (blocked.value) return props.labels.rename_conflict
    if (state === 'applied') return props.labels.jobState_succeeded
    if (state === 'failed' || state === 'cancelled') return props.labels['jobState_' + state]
    return job.value ? props.labels['jobState_' + job.value.state] || job.value.state : props.labels.renameSubmitError
  }
  if (plan.value?.warnings.includes('write_blocked')) return props.labels.renameWriteBlocked
  if (props.readOnly || plan.value?.warnings.includes('read_only')) return props.labels.renameReadOnly
  if (blocked.value) return props.labels.conflictsDetected
  if (!plan.value?.items.some(item => item.operation !== 'keep')) return props.labels.renameUnchanged
  return props.labels.noConflictsDetected
})
const operations = {
  rename: 'renameFile', rename_dir: 'renameDir', move_with_dir: 'renameWithDir',
  keep: 'renameKeep', conflict: 'renameConflictTag',
}
function reason(code: string) {
  return props.labels['rename_' + code] || code
}
</script>

<template>
  <section class="files-workshop-view">
    <header class="workshop-header">
      <h2>{{ labels.filesRenamePlanner }}</h2>
      <p>{{ labels.fileAuditReadOnly }}</p>
    </header>

    <div class="rename-engine-card">
      <div class="card-header-bar">
        <div class="header-left">
          <span class="header-title">{{ labels.namingPattern }}</span>
          <span class="scope-pill font-code">{{ scopeLabel }}</span>
        </div>
        <label class="select-wrapper">
          {{ labels.patternPreset }}
          <select v-model="selectedPreset" :disabled="busy" class="preset-select font-code" @change="choosePreset">
            <option v-for="[name, label] in presets" :key="name" :value="name">{{ labels[label] }}</option>
            <option value="custom">{{ labels.presetCustom }}</option>
          </select>
        </label>
      </div>
      <div class="card-body">
        <label class="field-label font-code" :for="movie ? 'movie-naming-pattern' : 'tv-naming-pattern'">{{ labels.patternTemplate }}</label>
        <div class="pattern-action-row">
          <input :id="movie ? 'movie-naming-pattern' : 'tv-naming-pattern'" v-model="pattern" class="pattern-input font-code"
            :disabled="busy" @input="selectedPreset = 'custom'" @keydown.enter.prevent="preview" />
          <button :class="['btn', canExecute ? 'btn-outline' : 'btn-primary']"
            :disabled="disabled || busy || previewing || !pattern.trim()" type="button" @click="preview">
            {{ previewing ? labels.previewing : labels.dryRunSimulation }}
          </button>
        </div>
        <div class="tokens-list" :aria-label="labels.availableTokens">
          <button v-for="token in tokens" :key="token" class="token-pill font-code" :disabled="busy"
            type="button" @click="appendToken(token)">{{ '${' + token + '}' }}</button>
        </div>
      </div>
    </div>

    <div v-if="error" role="alert" class="audit-alert">{{ error }}</div>
    <div v-if="plan" class="rename-plan-card">
      <div class="card-header-bar" :class="{ 'plan-header--conflict': blocked }">
        <div class="header-left">
          <span class="header-title">{{ labels.renamePlanPreview }}</span>
          <span class="font-code">{{ fileCount }} {{ labels.files }}</span>
        </div>
        <div class="plan-header-actions">
          <button type="button" class="btn-preview-action" :aria-expanded="!collapsed" @click="collapsed = !collapsed">
            {{ collapsed ? labels.expandPreview : labels.collapsePreview }}
          </button>
          <button type="button" class="btn-preview-action" :disabled="busy" @click="clear">{{ labels.closePreview }}</button>
        </div>
      </div>
      <div class="result-info" :class="{ warning: blocked || canRefresh }" role="status">
        <span v-if="job" class="font-code">#{{ job.id }}</span>
        {{ summary }}
        <span v-if="submitted && plan.state === 'applied' && plan.indexState === 'updated'">{{ labels.renameIndexUpdated }}</span>
        <span v-else-if="submitted && plan.state === 'applied' && plan.indexState === 'pending'">{{ labels.renameIndexPending }}</span>
        <button v-if="submitted && plan.state === 'applied' && plan.indexState === 'pending'" type="button" class="btn btn-outline"
          :disabled="retryingIndex" @click="retryIndex">{{ labels.renameRetryIndex }}</button>
        <button v-if="canRefresh" type="button" class="btn btn-outline" :disabled="checking" @click="refreshStatus">{{ labels.refresh }}</button>
        <span v-if="movedWithDirectory">{{ movedWithDirectory === 1 ? labels.renameCollateralOne : labels.renameCollateral.replace('{count}', String(movedWithDirectory)) }}</span>
      </div>
      <p v-for="warning in plan.warnings" :key="warning" class="warning plan-warning">{{ reason(warning) }}</p>
      <div v-show="!collapsed" class="preview-items-list">
        <div v-for="entry in plan.items" :key="entry.currentPath" class="rename-row"
          :class="{ 'rename-row--conflict': entry.conflict || entry.status === 'needs_review' || entry.status === 'failed' }">
          <div class="tags">
            <span class="operation-tag font-code" :class="'operation-tag--' + entry.operation">
              {{ labels[operations[entry.operation]] || entry.operation }}
            </span>
            <span>{{ labels['renameKind_' + entry.kind] || entry.kind }}</span>
            <span v-if="submitted && (job || plan.state !== 'previewed')" class="file-result">{{ labels['renameStatus_' + entry.status] || entry.status }}</span>
          </div>
          <div class="rename-paths font-code">
            <span class="current-path">{{ entry.currentPath }}</span>
            <template v-if="entry.plannedPath && entry.plannedPath !== entry.currentPath">
              <span class="path-arrow" aria-hidden="true">→</span>
              <span class="planned-path">{{ entry.plannedPath }}</span>
            </template>
            <span v-if="entry.reason" class="warning">{{ reason(entry.reason) }}</span>
          </div>
        </div>
      </div>
    </div>

    <slot />

    <div v-if="canExecute || submitting" class="sticky-action-bar">
      <div class="action-bar-left">
        <strong>{{ scopeLabel }}</strong>
        <span class="font-code">{{ fileCount }} {{ labels.files }}</span>
      </div>
      <div class="action-bar-right">
        <button class="btn btn-ghost" type="button" :disabled="submitting" @click="clear">{{ labels.closePreview }}</button>
        <button class="btn btn-primary" type="button" :disabled="!canExecute" @click="execute">
          {{ submitting ? labels.loading : labels.executeRename }}
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.files-workshop-view { display: flex; flex-direction: column; gap: 12px; width: 100%; min-width: 0; }
.workshop-header h2 { font-size: 1rem; margin: 0; }
.workshop-header p { margin: .25rem 0 0; color: var(--on-surface-variant); font-size: .8125rem; }
.rename-engine-card, .rename-plan-card { border: 1px solid var(--outline-variant); border-radius: var(--radius-md); background: var(--surface-container); overflow: hidden; }
.card-header-bar, .sticky-action-bar { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; padding: 8px 12px; gap: 8px; background: var(--surface-container-high); }
.header-left, .plan-header-actions, .tokens-list, .result-info, .select-wrapper, .action-bar-left, .action-bar-right {
  display: flex; align-items: center; flex-wrap: wrap; gap: 8px; font-size: .75rem; min-width: 0; overflow-wrap: anywhere;
}
.header-title { font-weight: 600; color: var(--on-surface); }
.scope-pill, .field-label { color: var(--primary); }
.card-body { display: grid; gap: .5rem; padding: 10px 12px; }
.field-label { font-size: .6875rem; }
.pattern-action-row { display: flex; gap: 8px; }
.pattern-input, .preset-select { border: 1px solid var(--outline-variant); border-radius: 4px; padding: 6px 10px; background: var(--surface-container-lowest); color: var(--on-surface); font-size: .75rem; min-width: 0; }
.pattern-input { flex: 1; }
.tokens-list { gap: 5px; }
.token-pill, .btn-preview-action { border: 1px solid var(--outline-variant); border-radius: 4px; padding: 4px 7px; background: var(--surface-container-low); color: var(--on-surface); cursor: pointer; font-size: .6875rem; }
.token-pill { color: var(--secondary); }
.token-pill:hover, .btn-preview-action:hover { border-color: var(--primary); color: var(--primary); }
button:disabled { cursor: default; opacity: .55; }
.result-info, .plan-warning { padding: 8px 12px; margin: 0; font-size: .8125rem; }
.warning, .audit-alert { color: var(--error); font-size: .8125rem; overflow-wrap: anywhere; }
.preview-items-list { max-height: 42dvh; overflow-y: auto; background: var(--surface-container-lowest); }
.rename-row { display: flex; align-items: center; gap: 12px; padding: 9px 12px; border-top: 1px solid var(--outline-variant); }
.rename-row--conflict, .plan-header--conflict { background: color-mix(in srgb, var(--error) 8%, transparent); }
.tags { flex: 0 0 110px; display: grid; justify-items: start; gap: 4px; font-size: .6875rem; color: var(--on-surface-variant); }
.operation-tag { padding: 3px 5px; border-radius: 3px; font-size: .625rem; font-weight: 600; background: var(--surface-container-high); }
.operation-tag--rename_dir, .operation-tag--move_with_dir { color: var(--primary); }
.operation-tag--rename { color: var(--secondary); }
.operation-tag--conflict, .rename-row--conflict .file-result { color: var(--error); }
.rename-paths { flex: 1; min-width: 0; display: grid; align-items: center; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); gap: 8px; font-size: .75rem; overflow-wrap: anywhere; }
.current-path, .path-arrow { color: var(--on-surface-variant); }
.planned-path { color: var(--secondary); }
.rename-paths .warning, .current-path:only-child { grid-column: 1 / -1; }
.sticky-action-bar { position: sticky; bottom: 22px; border: 1px solid var(--outline-variant); border-radius: var(--radius-md); z-index: 25; background: var(--surface-container); box-shadow: 0 -6px 20px #0005; }
@media (max-width: 768px) {
  .sticky-action-bar { bottom: 0; }
  .token-pill, .btn-preview-action, .preset-select, .pattern-input, .pattern-action-row .btn, .action-bar-right .btn, .result-info .btn { min-height: 44px; }
}
@media (max-width: 700px) {
  .action-bar-right { flex-wrap: wrap; }
  .action-bar-right .btn { flex: 1; }
  .action-bar-right .btn-primary { flex-basis: 100%; }
  .pattern-action-row, .sticky-action-bar, .card-header-bar, .rename-row { align-items: stretch; flex-direction: column; gap: 8px; }
  .tags { display: flex; flex: auto; align-items: center; gap: 8px; }
  .rename-paths { grid-template-columns: 1fr; gap: 4px; }
  .path-arrow { transform: rotate(90deg); margin: 0 auto; }
  .preset-select { flex: 1; }
}
</style>
