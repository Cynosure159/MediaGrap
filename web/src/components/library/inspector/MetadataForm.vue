<script setup lang="ts">
import { computed } from 'vue'
import MovieFieldLock from './MovieFieldLock.vue'
import type { MovieDraft } from './MovieOverviewTab.vue'

const props = defineProps<{
  draft: MovieDraft
  isEditing: boolean
  locksDisabled?: boolean
  labels: Record<string, string>
}>()

const emit = defineEmits<{ toggleLock: [field: string] }>()

const yearInput = computed({
  get: () => props.draft.year ?? '',
  set: (value: string | number) => { props.draft.year = value === '' ? null : Number(value) },
})

const genresInput = computed({
  get: () => props.draft.genres.join(', '),
  set: (val: string) => {
    props.draft.genres = val.split(',').map(s => s.trim()).filter(Boolean)
  },
})
</script>

<template>
  <div class="meta-blocks-grid" :class="{ 'meta-blocks-grid--facts': !isEditing }">
    <!-- Row 1, Col 1: Release Date -->
    <div class="meta-card">
      <div class="meta-card-header">
        <span class="card-label-caps">{{ labels.releaseDate || '上映日期' }}</span>
        <MovieFieldLock field="year" :field-label="labels.releaseDate || 'year'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
      </div>
      <div v-if="!isEditing" class="meta-val font-code">
        {{ draft.year ?? '—' }}
      </div>
      <div v-else class="meta-input-wrap">
        <input v-model="yearInput" :aria-label="labels.releaseDate" type="number" class="card-input font-code" :placeholder="labels.yearPlaceholder || 'YYYY'" />
        <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14" class="meta-field-icon">
          <path d="M19 3h-1V1h-2v2H8V1H6v2H5c-1.11 0-1.99.9-1.99 2L3 19c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V8h14v11zM7 10h5v5H7z"/>
        </svg>
      </div>
    </div>

    <!-- Row 1, Col 2: Genres (Pill Badges) -->
    <div class="meta-card">
      <div class="meta-card-header">
        <span class="card-label-caps">{{ labels.genres || '类型' }}</span>
        <MovieFieldLock field="genres" :field-label="labels.genres || 'genres'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
      </div>
      <div v-if="!isEditing" class="genres-pills-list">
        <span v-for="g in draft.genres" :key="g" class="genre-tag-pill">
          {{ g }}
        </span>
        <span v-if="draft.genres.length === 0" class="genre-empty-hint">
          {{ labels.noGenres || '暂无分类' }}
        </span>
      </div>
      <input
        v-else
        v-model="genresInput" :aria-label="labels.genres"
        type="text"
        class="card-input"
        :placeholder="labels.genresPlaceholder || '剧情, 动作, 历史'"
      />
    </div>

    <!-- Row 2, Col 1: Director -->
    <div class="meta-card">
      <div class="meta-card-header">
        <span class="card-label-caps">{{ labels.director || '导演' }}</span>
        <MovieFieldLock field="directors" :field-label="labels.director || 'directors'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
      </div>
      <div v-if="!isEditing" class="meta-val meta-val-highlight">
        {{ draft.director || '—' }}
      </div>
      <input v-else v-model="draft.director" :aria-label="labels.director" type="text" class="card-input" :placeholder="labels.directorPlaceholder || '导演'" />
    </div>

    <!-- Row 2, Col 2: Writers -->
    <div class="meta-card">
      <div class="meta-card-header">
        <span class="card-label-caps">{{ labels.writers || '编剧' }}</span>
        <MovieFieldLock field="writers" :field-label="labels.writers || 'writers'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
      </div>
      <div v-if="!isEditing" class="meta-val" :title="draft.writers">
        {{ draft.writers || '—' }}
      </div>
      <input v-else v-model="draft.writers" :aria-label="labels.writers" type="text" class="card-input" :placeholder="labels.writerPlaceholder || '编剧、剧本'" />
    </div>

    <!-- Row 3: Studio / Production (Full Width across 2 columns) -->
    <div class="meta-card meta-card-full">
      <div class="meta-card-header">
        <span class="card-label-caps">{{ labels.studio || '制作公司' }}</span>
        <MovieFieldLock field="studios" :field-label="labels.studio || 'studios'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
      </div>
      <div v-if="!isEditing" class="meta-val" :title="draft.studio">
        {{ draft.studio || '—' }}
      </div>
      <input v-else v-model="draft.studio" :aria-label="labels.studio" type="text" class="card-input" :placeholder="labels.studioPlaceholder || '制作公司'" />
    </div>
  </div>
</template>

<style scoped>
.meta-blocks-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 0 20px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
}

.meta-card {
  border-bottom: 1px solid var(--border-subtle);
  padding: 9px 2px;
  min-height: 46px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  justify-content: center;
  min-width: 0;
  max-width: 100%;
  box-sizing: border-box;
  overflow: hidden;
}

.meta-card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}

.meta-card-full {
  grid-column: 1 / -1;
  min-width: 0;
  max-width: 100%;
}

.card-label-caps {
  font-size: 10px;
  font-weight: 700;
  color: var(--primary, #c0c1ff);
  letter-spacing: 0.05em;
  line-height: 1;
}

.meta-val {
  font-size: 13px;
  font-weight: 500;
  color: var(--on-surface, #dce1fb);
  overflow-wrap: anywhere;
}

.meta-val-highlight {
  font-weight: 600;
  color: var(--primary, #c0c1ff);
}

.meta-input-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.meta-field-icon {
  position: absolute;
  right: 8px;
  color: var(--outline, #908fa0);
  pointer-events: none;
}

.card-input {
  width: 100%;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  font-size: 12px;
  padding: 4px 8px;
  outline: none;
  transition: border-color 0.15s ease;
}

.card-input:focus {
  border-color: var(--primary, #c0c1ff);
}

.genres-pills-list {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}

.genre-tag-pill {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: var(--radius-sm, 0.25rem);
  background: var(--surface-container-high, #23293c);
  border: 1px solid var(--outline-variant, #2e3447);
  color: var(--on-surface, #dce1fb);
}

.genre-empty-hint {
  font-size: 12px;
  color: var(--outline, #908fa0);
}

.meta-blocks-grid--facts {
  grid-template-columns: minmax(0, 1fr);
  gap: 0;
}

.meta-blocks-grid--facts .meta-card {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 38px;
  padding: 9px 0;
}

.meta-blocks-grid--facts .meta-card-header {
  flex-shrink: 0;
}

.meta-blocks-grid--facts .meta-val,
.meta-blocks-grid--facts .genres-pills-list {
  text-align: right;
  justify-content: flex-end;
}

.meta-blocks-grid--facts .card-label-caps {
  color: var(--outline);
  font-size: 12px;
  font-weight: 500;
  letter-spacing: 0;
}

@media (max-width: 480px) {
  .meta-blocks-grid {
    grid-template-columns: 1fr;
    gap: 8px;
  }
}

</style>
