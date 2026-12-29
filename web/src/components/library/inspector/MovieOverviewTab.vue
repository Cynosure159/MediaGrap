<script setup lang="ts">
import { formatFileSize } from "./formatFileSize"
import { computed } from 'vue'
import type { CastMember, MediaInspection, MediaItem } from '@/api/types'
import type { CastMember as DisplayCastMember } from './MovieCastTab.vue'
import MetadataForm from './MetadataForm.vue'
import MovieFieldLock from './MovieFieldLock.vue'

export interface MovieDraft {
  title: string
  originalTitle: string
  year: number | null
  overview: string
  runtimeMinutes: number | null
  genres: string[]
  posterUrl: string
  backdropUrl: string
  director: string
  writers: string
  studio: string
  rating: number | null
  votes: number | null
  contentRating: string
  cast: CastMember[]
  lockedFields: string[]
}

const props = withDefaults(defineProps<{
  draft: MovieDraft
  cast?: DisplayCastMember[]
  item: MediaItem
  isEditing: boolean
  locksDisabled?: boolean
  labels: Record<string, string>
  inspection?: MediaInspection | null
}>(), {
  inspection: null,
})

const emit = defineEmits<{ toggleLock: [field: string] }>()

const streamSummary = computed(() => {
  const video = props.inspection?.video[0]
  const audio = props.inspection?.audio[0]
  const values: string[] = []
  if (video) values.push(`Video: ${video.width}×${video.height} ${video.codec.toUpperCase()}`)
  if (audio) values.push(`Audio: ${audio.codec.toUpperCase()} ${audio.channelLayout || `${audio.channels} ch`}`)
  return values.join(' • ')
})
</script>

<template>
  <section class="overview-view">

    <p v-if="isEditing" class="lock-help" role="note">{{ labels.movieLocksHelp || 'Field locks protect against provider replacement only after saving. Manual edits remain allowed. Confirm the NFO preview to save changes. Cancel discards unsaved lock changes.' }}</p>

    <div class="overview-body-layout" :class="{ 'overview-body-layout--editing': isEditing }">

      <div class="editorial-main-col">
        <!-- ── Plot Summary ── -->
        <div class="plot-section" :class="{ 'plot-section--editing': isEditing }">
          <div class="plot-box">
            <div class="plot-header">
              <span class="card-label-caps">{{ labels.plotSummary || '剧情简介' }}</span>
              <MovieFieldLock field="overview" :field-label="labels.plotSummary || 'Plot summary'" :locked-fields="draft.lockedFields" :disabled="!isEditing || locksDisabled" :labels="labels" @toggle="emit('toggleLock', $event)" />
            </div>

            <!-- View Mode: Clean readable text -->
            <p v-if="!isEditing" class="plot-paragraph">
              {{ draft.overview || labels.noOverview || '暂无剧情简介。' }}
            </p>

            <!-- Edit Mode: Textarea editor -->
            <textarea
              v-else
              v-model="draft.overview"
              :aria-label="labels.plotSummary"
              class="plot-textarea"
              rows="4"
              :placeholder="labels.enterPlot || '输入电影剧情简介...'"
            ></textarea>
          </div>
        </div>

        <section v-if="!isEditing && cast?.length" class="cast-summary">
          <h2 class="card-label-caps">{{ labels.castTab }}</h2>
          <ul>
            <li v-for="person in cast.slice(0, 5)" :key="person.id">
              {{ person.name }} <small>{{ person.role }}</small>
            </li>
          </ul>
        </section>

        <!-- ── File Info Audit Card ── -->
        <div class="file-info-card">
          <div class="file-icon-box">
            <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16">
              <path d="M4 6H2v14c0 1.1.9 2 2 2h14v-2H4V6zm16-4H8c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm0 14H8V4h12v12z"/>
            </svg>
          </div>
          <div class="file-details">
            <div class="file-path-row">
              <p class="file-path font-code" :title="item.relativePath">{{ item.relativePath }}</p>
            </div>
            <div class="file-specs">
              <span class="dot" :class="inspection ? (inspection.video.length ? 'dot-ok' : 'dot-warning') : 'dot-ok'"></span>
              <span class="status-txt">{{ inspection ? (inspection.video.length ? (labels.fileHealthy || 'HEALTHY') : (labels.fileUnprobed || 'UNPROBED')) : (labels.fileHealthy || 'HEALTHY') }}</span>
              <span class="meta-sep">|</span>
              <span class="stream-summary font-code">{{ streamSummary || labels.mediaInfoUnavailable }}</span>
            </div>
          </div>

          <div class="file-size-divider"></div>

          <div class="file-size-box">
            <span class="size-val font-code">{{ formatFileSize(item.fileSize) }}</span>
            <span class="size-lbl font-code">{{ labels.fileSize || 'FILE SIZE' }}</span>
          </div>
        </div>
      </div>
      <aside class="editorial-facts-col">
        <MetadataForm :draft="draft" :is-editing="isEditing" :locks-disabled="locksDisabled" :labels="labels" @toggle-lock="emit('toggleLock', $event)" />
      </aside>
    </div>
  </section>
</template>

<style scoped>
.lock-help {
  margin: 0;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 12px;
  line-height: 1.5;
}
.overview-view {
  position: relative;
  z-index: 1;
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  overflow-x: clip;
  flex-shrink: 0;
}

.overview-body-layout {
  position: relative;
  z-index: 1;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 260px;
  gap: 28px;
  align-items: start;
  padding: 20px 24px 28px;
}

.overview-body-layout--editing {
  grid-template-columns: minmax(0, 1fr);
}

.editorial-main-col {
  grid-column: 1;
  grid-row: 1;
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-width: 0;
}

.editorial-facts-col {
  grid-column: 2;
  grid-row: 1;
  min-width: 0;
}

.overview-body-layout--editing .editorial-facts-col,
.overview-body-layout--editing .editorial-main-col {
  grid-column: 1;
  grid-row: auto;
}

.plot-section {
  background: transparent;
  padding: 0;
}

.plot-section--editing {
  background: var(--surface-container);
  border: 1px solid var(--outline-variant);
  border-radius: var(--radius-lg);
  padding: 14px;
}

@container inspector (max-width: 720px) {
  .overview-body-layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 20px;
    padding: 16px;
  }
  .editorial-main-col, .editorial-facts-col {
    grid-column: 1;
    grid-row: auto;
    width: 100%;
  }
}

.dot-warning {
  background: var(--tertiary, #ffb95f);
}

/* ── Plot Summary Card ── */
.plot-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  max-width: 100%;
}

.plot-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.card-label-caps {
  font-size: 9px;
  font-weight: 700;
  text-transform: uppercase;
  color: var(--outline, #908fa0);
  letter-spacing: 0.06em;
}

.plot-paragraph {
  font-size: 12px;
  line-height: 1.65;
  color: var(--on-surface, #dce1fb);
  margin: 0;
  white-space: pre-wrap;
  word-break: break-word;
  overflow-wrap: anywhere;
}

.plot-textarea {
  width: 100%;
  max-width: 100%;
  box-sizing: border-box;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-sm, 0.25rem);
  color: var(--on-surface, #dce1fb);
  font-family: inherit;
  font-size: 12px;
  line-height: 1.6;
  padding: 8px 10px;
  resize: vertical;
  min-height: 80px;
}

.plot-textarea:focus {
  outline: none;
  border-color: var(--primary, #c0c1ff);
}

/* ── File Info Card ───────────────────────────────────────────────── */
.file-info-card {
  background: var(--surface-container-low, #151b2d);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  padding: 8px 12px;
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: auto;
  width: 100%;
  max-width: 100%;
  min-width: 0;
  box-sizing: border-box;
  overflow: hidden;
}

.file-icon-box {
  width: 28px;
  height: 28px;
  border-radius: var(--radius-sm, 0.25rem);
  background: var(--surface-container-highest, #2e3447);
  color: var(--tertiary, #ffb95f);
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.file-details {
  flex: 1;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
}

.file-path {
  font-size: 11px;
  color: var(--on-surface, #dce1fb);
  margin: 0 0 2px 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 100%;
}

.file-specs {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.status-txt {
  font-size: 9px;
  font-weight: 700;
  color: var(--secondary, #4edea3);
  letter-spacing: 0.04em;
}

.meta-sep {
  color: var(--outline-variant, #2e3447);
}

.stream-summary {
  font-size: 10px;
}

.file-size-divider {
  width: 1px;
  height: 20px;
  background: var(--outline-variant, #2e3447);
}

.file-size-box {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  flex-shrink: 0;
  min-width: 50px;
}

.size-val {
  font-size: 11px;
  font-weight: 700;
  color: var(--on-surface, #dce1fb);
}

.size-lbl {
  font-size: 8px;
  color: var(--outline, #908fa0);
  letter-spacing: 0.05em;
}

.cast-summary h2 { margin: 0 0 8px; }
.cast-summary ul { list-style: none; margin: 0; padding: 0; display: flex; gap: 16px; flex-wrap: wrap; }
.cast-summary small { color: var(--on-surface-variant); }
</style>
