<script setup lang="ts">
import { shallowRef } from 'vue'
import type { NfoRaw } from '@/api/types'

const props = defineProps<{
  raw: NfoRaw | null
  unreadable: boolean
  labels: Record<string, string>
  readOnly: boolean
  disabled: boolean
}>()

const emit = defineEmits<{
  saveToNfo: []
}>()

const copied = shallowRef(false)

async function copyXml() {
  try {
    if (!props.raw?.content) return
    await navigator.clipboard.writeText(props.raw.content)
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    // fallback
  }
}
</script>

<template>
  <section class="nfo-workshop-view">
    <div class="workshop-header">
      <div class="header-left">
        <h2>{{ labels.nfoOriginal }}</h2>
      </div>
      <div class="workshop-actions">
        <button class="btn btn-outline" type="button" :disabled="!raw?.content" @click="copyXml">
          <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14">
            <path d="M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z"/>
          </svg>
          {{ copied ? (labels.copied || 'Copied!') : (labels.copy || 'Copy XML') }}
        </button>
        <button v-if="!readOnly" :disabled="!raw || disabled" class="btn btn-primary" type="button" @click="emit('saveToNfo')">
          <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14">
            <path d="M17 3H5c-1.11 0-2 .9-2 2v14c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2V7l-4-4zm-5 16c-1.66 0-3-1.34-3-3s1.34-3 3-3 3 1.34 3 3-1.34 3-3 3zm3-10H5V5h10v4z"/>
          </svg>
          {{ labels.previewTvNfo }}
        </button>
      </div>
    </div>

    <p v-if="unreadable" role="alert">{{ labels.nfo_read_failed }}</p>
    <p v-else-if="!raw" role="status">{{ labels.loading }}</p>
    <div v-else class="xml-editor-canvas">
      <div class="xml-canvas-header">
        <div class="file-tag font-code">{{ raw.targetPath }}</div>
        <div class="encoding-tag font-code">UTF-8 · XML</div>
      </div>
      <pre class="xml-code font-code"><code>{{ raw.exists ? raw.content || labels.nfoEmpty : labels.nfoMissing }}</code></pre>
    </div>
  </section>
</template>

<style scoped>
.nfo-workshop-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
}

.workshop-header {
  display: flex;
  flex-wrap: wrap;
  gap: .5rem;
  align-items: center;
  justify-content: space-between;
}
.header-left h2 { margin: 0; font-size: 1rem; }
.workshop-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.xml-editor-canvas {
  background: var(--surface-container);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-lg, 0.5rem);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}

.xml-canvas-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 14px;
  background: var(--surface-container-high);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
}

.file-tag {
  overflow-wrap: anywhere;
  font-size: 12px;
  font-weight: 700;
  color: var(--primary, #c0c1ff);
}

.encoding-tag {
  flex: none;
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.xml-code {
  margin: 0;
  padding: 16px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--on-surface, #dce1fb);
  overflow-x: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 520px;
}
@media (max-width: 760px) {
  .workshop-actions .btn { min-height: 44px; }
}
</style>
