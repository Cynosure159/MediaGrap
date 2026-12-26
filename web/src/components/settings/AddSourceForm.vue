<script setup lang="ts">
import { ref } from 'vue'
import type { Source, SourceExclusionRule } from '@/api/library'
defineProps<{
  mediaRoots: string[]
  labels: Record<string, string>
}>()

const sourceName = defineModel<string>('sourceName', { required: true })
const sourcePath = defineModel<string>('sourcePath', { required: true })
const sourceType = defineModel<Source['sourceType']>('sourceType', { default: 'mixed' })
const sourceExclusionRules = defineModel<SourceExclusionRule[]>('sourceExclusionRules', { default: () => [] })

const emit = defineEmits<{
  add: []
}>()

const exclusionKind = ref<'path' | 'name'>('path')
const exclusionPattern = ref('')

function addExclusion() {
  const pattern = exclusionPattern.value.trim()
  if (!pattern) return
  sourceExclusionRules.value = [...sourceExclusionRules.value, { matchKind: exclusionKind.value, pattern }]
  exclusionPattern.value = ''
}

function removeExclusion(index: number) {
  sourceExclusionRules.value = sourceExclusionRules.value.filter((_, itemIndex) => itemIndex !== index)
}
</script>

<template>
  <form class="source-form" @submit.prevent="emit('add')">
    <div class="form-grid">
      <div class="field-group">
        <label for="new-source-name" class="field-label">
          <svg class="field-label-icon" viewBox="0 0 24 24" fill="currentColor">
            <path d="M10 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2h-8l-2-2z"/>
          </svg>
          <span>{{ labels.sourceType || labels.source }}</span>
        </label>
        <select
          id="new-source-name"
          v-model="sourceType"
          class="input-control select-control"
          required
        >
          <option value="mixed">{{ labels.sourceTypeMixed || 'Mixed' }}</option>
          <option value="movie">{{ labels.sourceTypeMovie || labels.movies || 'Movies' }}</option>
          <option value="tv">{{ labels.sourceTypeTV || labels.tvShows || 'TV shows' }}</option>
        </select>
      </div>

      <div class="field-group">
        <label for="new-source-label" class="field-label">{{ labels.sourceName || labels.source }}</label>
        <input
          id="new-source-label"
          v-model="sourceName"
          class="input-control"
          required
          :placeholder="labels.sourceNamePlaceholder || 'Media library'"
        />
      </div>

      <div class="field-group">
        <label for="new-source-path" class="field-label">
          <svg class="field-label-icon" viewBox="0 0 24 24" fill="currentColor">
            <path d="M20 18c1.1 0 1.99-.9 1.99-2L22 6c0-1.1-.9-2-2-2H4c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2H0v2h24v-2h-4zM4 6h16v10H4V6z"/>
          </svg>
          <span>{{ labels.containerPath }}</span>
        </label>
        <input
          id="new-source-path"
          v-model="sourcePath"
          class="input-control font-data"
          list="media-roots"
          required
          :placeholder="labels.sourcePathPlaceholder || '/media/movies'"
        />
        <datalist id="media-roots">
          <option v-for="root in mediaRoots" :key="root" :value="root" />
        </datalist>
      </div>

      <div class="form-action">
        <button type="submit" class="btn btn-primary add-button" :disabled="!sourceName || !sourcePath">
          <svg class="btn-icon" viewBox="0 0 24 24" fill="currentColor">
            <path d="M19 13h-6v6h-2v-6H5v-2h6V5h2v6h6v2z"/>
          </svg>
          <span>{{ labels.addSource }}</span>
        </button>
      </div>
    </div>
    <div class="source-exclusion-editor">
      <label class="field-label">{{ labels.sourceExclusions || 'Exclude from this source' }}</label>
      <div class="exclusion-row">
        <select v-model="exclusionKind" class="input-control exclusion-kind">
          <option value="path">{{ labels.excludePath || 'Path' }}</option>
          <option value="name">{{ labels.excludeName || 'Name' }}</option>
        </select>
        <input v-model="exclusionPattern" class="input-control" :placeholder="labels.excludePlaceholder || 'extras/**'" @keydown.enter.prevent="addExclusion" />
        <button type="button" class="btn btn-outline btn-sm" @click="addExclusion">{{ labels.addExclusion || 'Add' }}</button>
      </div>
      <ul v-if="sourceExclusionRules.length" class="exclusion-list">
        <li v-for="(rule, index) in sourceExclusionRules" :key="`${rule.matchKind}-${rule.pattern}-${index}`">
          <span class="spec-pill">{{ rule.matchKind }}</span><code>{{ rule.pattern }}</code>
          <button type="button" class="btn btn-ghost btn-sm" @click="removeExclusion(index)">×</button>
        </li>
      </ul>
    </div>
  </form>
</template>

<style scoped>
.source-form {
  margin-bottom: 24px;
  padding: 16px 20px;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-lg, 0.5rem);
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr auto;
  gap: 16px;
  align-items: flex-end;
}

.field-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.field-label {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--on-surface-variant, #c7c4d7);
}

.field-label-icon {
  width: 14px;
  height: 14px;
  color: var(--primary, #c0c1ff);
}

.input-control {
  width: 100%;
  height: 38px;
  padding: 0 12px;
  background: var(--surface-container-low, #151b2d);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  font-size: 13px;
  outline: none;
  transition: all 0.15s ease;
}

.input-control:focus {
  border-color: var(--primary, #c0c1ff);
  box-shadow: 0 0 0 2px rgba(192, 193, 255, 0.15);
}

.font-data {
  font-family: var(--font-code, monospace);
}

.select-control {
  cursor: pointer;
  appearance: none;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 24 24' fill='%23908fa0'%3E%3Cpath d='M7 10l5 5 5-5z'/%3E%3C/svg%3E");
  background-repeat: no-repeat;
  background-position: right 10px center;
  padding-right: 28px;
}

.select-control option {
  background: var(--surface-container-high, #23293c);
  color: var(--on-surface, #dce1fb);
}

.add-button {
  height: 38px;
  padding: 0 18px;
  font-weight: 600;
}

.source-exclusion-editor { display: flex; flex-direction: column; gap: 7px; margin-top: 14px; }
.exclusion-row { display: grid; grid-template-columns: 110px minmax(0, 1fr) auto; gap: 8px; align-items: center; }
.exclusion-kind { width: auto; }
.exclusion-list { display: flex; flex-wrap: wrap; gap: 6px; padding: 0; margin: 0; list-style: none; }
.exclusion-list li { display: inline-flex; align-items: center; gap: 6px; padding: 3px 6px 3px 8px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, .25rem); color: var(--on-surface-variant, #c7c4d7); font: 11px var(--font-code, monospace); }
.exclusion-list code { overflow-wrap: anywhere; }

.btn-icon {
  width: 16px;
  height: 16px;
  margin-right: 6px;
}

@media (max-width: 768px) {
  .form-grid {
    grid-template-columns: 1fr;
  }
  .exclusion-row { grid-template-columns: 1fr; }
}
</style>
