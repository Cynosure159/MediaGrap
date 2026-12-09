<script setup lang="ts">
import type { InspectorTab } from '@/router'

defineProps<{
  activeTab: InspectorTab
  hasDetail: boolean
  labels: Record<string, string>
}>()

const emit = defineEmits<{ selectTab: [tab: InspectorTab] }>()

const tabs = [
  { id: 'overview', label: 'overview', shortLabel: 'overview', path: 'M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm-5 14H7v-2h7v2zm3-4H7v-2h10v2zm0-4H7V7h10v2z' },
  { id: 'artwork', label: 'artworkTab', shortLabel: 'artworkShort', path: 'M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z' },
  { id: 'cast', label: 'castTab', shortLabel: 'castShort', path: 'M16 11c1.66 0 2.99-1.34 2.99-3S17.66 5 16 5c-1.66 0-3 1.34-3 3s1.34 3 3 3zm-8 0c1.66 0 2.99-1.34 2.99-3S9.66 5 8 5C6.34 5 5 6.34 5 8s1.34 3 3 3zm0 2c-2.33 0-7 1.17-7 3.5V19h14v-2.5c0-2.33-4.67-3.5-7-3.5zm8 0c-.29 0-.62.02-.97.05 1.16.84 1.97 1.97 1.97 3.45V19h6v-2.5c0-2.33-4.67-3.5-7-3.5z' },
  { id: 'nfo', label: 'nfoRaw', shortLabel: '', path: 'M9.4 16.6L4.8 12l4.6-4.6L8 6l-6 6 6 6 1.4-1.4zm5.2 0l4.6-4.6-4.6-4.6L16 6l6 6-6 6-1.4-1.4z' },
  { id: 'files', label: 'fileAudit', shortLabel: 'filesShort', path: 'M20 6h-8l-2-2H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V8c0-1.1-.9-2-2-2zm0 12H4V8h16v10z' },
] as const
</script>

<template>
  <nav class="workshop-tabs">
    <button v-for="tab in tabs" :key="tab.id" class="tab-btn" type="button"
      :class="{ 'tab-btn--active': activeTab === tab.id }"
      :aria-current="activeTab === tab.id ? 'page' : undefined"
      :aria-label="labels[tab.label]" :title="labels[tab.label]"
      :disabled="!hasDetail" @click="emit('selectTab', tab.id)">
      <svg aria-hidden="true" class="tab-icon" viewBox="0 0 24 24" fill="currentColor" width="14" height="14">
        <path :d="tab.path" />
      </svg>
      <span class="full-label">{{ labels[tab.label] }}</span>
      <span class="short-label">{{ tab.id === 'nfo' ? 'NFO' : labels[tab.shortLabel] || labels[tab.label] }}</span>
    </button>
  </nav>
</template>

<style scoped>
.workshop-tabs {
  position: sticky;
  top: 0;
  z-index: 20;
  flex-shrink: 0;
  display: flex;
  align-items: stretch;
  gap: 24px;
  height: 44px;
  padding: 0 24px;
  box-sizing: border-box;
  background: var(--surface-base);
  border-bottom: 1px solid var(--outline-variant);
  overflow-x: auto;
  scrollbar-width: none;
}

.tab-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  gap: 6px;
  padding: 0;
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  color: var(--on-surface-variant);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
}

.tab-icon { opacity: 0.6; }
.tab-btn:hover:not(:disabled) { color: var(--primary); }
.tab-btn--active {
  color: var(--on-surface);
  border-bottom-color: var(--primary);
  font-weight: 600;
}
.tab-btn--active .tab-icon { color: var(--primary); opacity: 1; }
.tab-btn:disabled { cursor: default; }
.short-label { display: none; }

@media (max-width: 760px) {
  .workshop-tabs { gap: 0; padding: 0 4px; }
  .tab-btn { flex: 1; padding: 0 3px; }
  .full-label, .tab-icon { display: none; }
  .short-label { display: inline; }
}
</style>
