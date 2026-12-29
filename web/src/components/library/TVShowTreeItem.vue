<script setup lang="ts">
import { computed } from 'vue'
import type { TVEpisode, TVSelection, TVShow, TVShowDetail } from '@/api/library'
import { findMissingAiredEpisodes, formatSeasonEpisodeCode } from '@/composables/tvMissingEpisodes'

const props = defineProps<{
  show: TVShow
  detail?: TVShowDetail
  expanded: boolean
  selected: TVSelection | null
  labels: Record<string, string>
}>()

const emit = defineEmits<{
  toggle: [showId: number]
  select: [selection: TVSelection]
  contextmenu: [event: MouseEvent, target: { kind: 'show'; show: TVShow } | { kind: 'episode'; show: TVShow; episode: TVEpisode }]
  more: [event: MouseEvent, target: { kind: 'show'; show: TVShow } | { kind: 'episode'; show: TVShow; episode: TVEpisode }]
}>()

const seasons = computed(() => {
  const grouped = new Map<number, TVEpisode[]>()
  for (const episode of props.detail?.episodes ?? []) {
    const episodes = grouped.get(episode.seasonNumber) ?? []
    episodes.push(episode)
    grouped.set(episode.seasonNumber, episodes)
  }
  const metadata = props.detail?.metadata?.episodes ?? []
  const trackingSeasons = props.detail?.tracking?.seasons ?? []
  const seasonNumbers = new Set<number>([...grouped.keys(), ...trackingSeasons.map(item => item.seasonNumber)])
  return [...seasonNumbers].sort((a, b) => a - b).map(seasonNumber => {
    const episodes = grouped.get(seasonNumber) ?? []
    const tracking = trackingSeasons.find(item => item.seasonNumber === seasonNumber)
    const missingEpisodes = tracking
      ? tracking.episodes
        .filter(item => item.status === 'missing_aired')
        .map(item => ({
          seasonNumber: item.seasonNumber,
          episodeNumber: item.episodeNumber,
          code: item.code || formatSeasonEpisodeCode(item.seasonNumber, item.episodeNumber),
          title: item.title || item.code || formatSeasonEpisodeCode(item.seasonNumber, item.episodeNumber),
          airDate: item.airDate,
        }))
      : findMissingAiredEpisodes(seasonNumber, episodes, metadata)
    return {
      seasonNumber,
      episodes,
      title: props.detail?.metadata.seasons?.find(item => item.seasonNumber === seasonNumber)?.title,
      missingEpisodes,
      trackingStatus: tracking?.status,
    }
  })
})

function episodeCode(episode: TVEpisode) {
  return formatSeasonEpisodeCode(episode.seasonNumber, episode.episodeStart)
}

function episodeTitle(episode: TVEpisode) {
  const metadata = props.detail?.metadata.episodes.find(
    item => item.seasonNumber === episode.seasonNumber && item.episodeNumber === episode.episodeStart
  )
  return metadata?.title || episode.titleHint || episode.relativePath.split('/').pop() || ''
}

function isShowActive(): boolean {
  if (!props.selected) return false
  return props.selected.showId === props.show.id && props.selected.kind === 'show'
}

function isSeasonActive(seasonNumber: number): boolean {
  if (!props.selected) return false
  return props.selected.showId === props.show.id && props.selected.kind === 'season' && props.selected.seasonNumber === seasonNumber
}

function isEpisodeActive(seasonNumber: number, episodeId: number): boolean {
  if (!props.selected) return false
  return props.selected.showId === props.show.id && props.selected.kind === 'episode' && props.selected.episodeId === episodeId
}
</script>

<template>
  <div class="tv-tree-node">
    <!-- Show Level Main Card (Movie media-row style with Left Expand Chevron) -->
    <div
      class="media-row group"
      :class="{ 'media-row--active': isShowActive() }"
      @click="emit('select', { kind: 'show', showId: show.id })"
      @contextmenu.prevent="emit('contextmenu', $event, { kind: 'show', show })"
    >
      <!-- Left Expand / Collapse Button -->
      <button
        class="tree-chevron-btn"
        :class="{ 'tree-chevron-btn--expanded': expanded }"
        :aria-expanded="expanded" :title="expanded ? labels.collapseSeasons : labels.expandSeasons"
        type="button"
        @click.stop="emit('toggle', show.id)"
      >
        <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14">
          <path d="M8.59 16.59L13.17 12 8.59 7.41 10 6l6 6-6 6-1.41-1.41z"/>
        </svg>
      </button>

      <div class="thumb-box">
        <img
          v-if="show.posterUrl || detail?.metadata?.posterUrl"
          :src="show.posterUrl || detail?.metadata?.posterUrl"
          :alt="show.title || show.titleHint"
          class="thumb-img"
          loading="lazy"
        />
        <div v-else class="thumb-placeholder">
          <svg viewBox="0 0 24 24" fill="currentColor" width="18" height="18" opacity="0.35">
            <path d="M21 3H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h5v2h8v-2h5c1.1 0 1.99-.9 1.99-2L23 5c0-1.1-.9-2-2-2zm0 14H3V5h18v12z"/>
          </svg>
        </div>
      </div>

      <!-- TV Show Info -->
      <button type="button" class="row-select row-info" :aria-current="isShowActive()" :aria-label="show.title || show.titleHint">
        <span class="title-primary" :title="show.title || show.titleHint">
          {{ show.title || show.titleHint }}
        </span>
        <span v-if="show.relativePath !== (show.title || show.titleHint)" class="title-sub" :title="show.relativePath">
          {{ show.relativePath }}
        </span>
        <span class="row-meta">
          <span class="year-txt font-code">{{ show.year ?? show.yearHint ?? '—' }}</span>
          <span class="spec-pills-wrap">
            <span class="spec-badge font-code">{{ show.seasonCount }} {{ labels.seasons || '季' }}</span>
            <span class="spec-badge font-code">{{ show.episodeCount }} {{ labels.episodes || '集' }}</span>
          </span>
        </span>
      </button>
      <button
        type="button"
        class="row-more-button"
        :aria-label="labels.contextMore || 'More actions'"
        :title="labels.contextMore || 'More actions'"
        aria-haspopup="menu"
        @click.stop="emit('more', $event, { kind: 'show', show })"
      >
        <span aria-hidden="true">⋯</span>
      </button>
    </div>

    <!-- Tree Children (Smooth, borderless hierarchy with guideline) -->
    <div v-if="expanded" class="tree-children">
      <!-- Loading State -->
      <div v-if="!detail" class="tree-loading">
        <span class="tree-spinner"></span>
        <span>{{ labels.loading || '正在加载季集...' }}</span>
      </div>

      <!-- Seasons & Episodes List -->
      <template v-else>
        <div
          v-for="{ seasonNumber, title, episodes, missingEpisodes, trackingStatus } in seasons"
          :key="seasonNumber"
          class="season-group"
        >
          <!-- Season Row -->
          <button type="button"
            class="season-row"
            :class="{ 'season-row--active': isSeasonActive(seasonNumber) }"
            :aria-current="isSeasonActive(seasonNumber)"
            @click="emit('select', { kind: 'season', showId: show.id, seasonNumber })"
          >
            <span class="season-name font-code" :title="title">
              {{ (labels.seasonFormat || 'Season {n}').replace('{n}', String(seasonNumber)) }}<template v-if="title && title !== labels.seasonFormat?.replace('{n}', String(seasonNumber))"> · {{ title }}</template>
            </span>
            <span class="season-counts">
              <span
                v-if="missingEpisodes.length"
                class="season-missing-badge font-code"
                :title="missingEpisodes.map(m => `${m.code} (${m.airDate})`).join(', ')"
              >
                {{ labels.missingEpisodes || 'Missing' }} {{ missingEpisodes.length }}
              </span>
                <span
                  v-if="trackingStatus && trackingStatus !== 'complete' && trackingStatus !== 'unknown' && !missingEpisodes.length"
                  class="season-tracking-status font-code"
                >
                  {{ labels[`tvTrackingStatus_${trackingStatus}`] || trackingStatus }}
                </span>
              <span class="season-ep-count font-code">{{ episodes.length }} {{ labels.episodes || '集' }}</span>
            </span>
          </button>

          <!-- Episode Rows -->
          <div class="episodes-list">
            <div
              v-for="episode in episodes"
              :key="episode.id"
              class="episode-row"
              :class="{ 'episode-row--active': isEpisodeActive(seasonNumber, episode.id) }"
              @click="emit('select', { kind: 'episode', showId: show.id, seasonNumber, episodeId: episode.id })"
              @contextmenu.prevent="emit('contextmenu', $event, { kind: 'episode', show, episode })"
            >
              <button type="button" class="row-select" :aria-current="isEpisodeActive(seasonNumber, episode.id)">
                <span class="episode-code font-code">{{ episodeCode(episode) }}</span>
                <span class="episode-title" :title="episodeTitle(episode)">
                  {{ episodeTitle(episode) }}
                </span>
                <span
                  class="dot"
                  :class="episode.sidecars.some(s => s.kind === 'nfo' && s.valid !== false) ? 'dot-ok' : 'dot-off'"
                  :title="episode.sidecars.some(s => s.kind === 'nfo' && s.valid !== false) ? (labels.nfoReady || 'NFO Complete') : (labels.nfoMissing || 'NFO Missing')"
                ></span>
              </button>
              <button
                type="button"
                class="row-more-button"
                :aria-label="labels.contextMore || 'More actions'"
                :title="labels.contextMore || 'More actions'"
                aria-haspopup="menu"
                @click.stop="emit('more', $event, { kind: 'episode', show, episode })"
              >
                <span aria-hidden="true">⋯</span>
              </button>
            </div>

            <!-- Read-only Missing Aired Episodes -->
            <div
              v-for="missing in missingEpisodes"
              :key="`missing-${missing.seasonNumber}-${missing.episodeNumber}`"
              class="episode-row episode-row--missing"
              :title="`${missing.code} · ${missing.title} (${missing.airDate})`"
            >
              <span class="episode-code episode-code--missing font-code">{{ missing.code }}</span>
              <span class="episode-title">{{ missing.title }}</span>
              <span class="missing-pill font-code">{{ labels.episodeMissing || 'Missing' }}</span>
            </div>
          </div>
        </div>
      </template>
    </div>
  </div>
</template>

<style scoped>
:where(.row-select, .season-row) { font-family: inherit; text-align: start; background-color: transparent; border: 0; cursor: pointer; }
.season-row, .episode-row { width: 100%; }
.season-tracking-status { color: var(--outline, #aeb4d4); }

.tv-tree-node {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

/* ── Show Main Row Card (Matched exactly with MediaCatalog.vue) ─────── */
.media-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px;
  border-radius: var(--radius-md, 0.5rem);
  background: transparent;
  cursor: pointer;
  transition: background-color 0.12s ease;
  user-select: none;
}

.media-row:hover {
  background: var(--surface-container-high);
}

.media-row--active {
  background: color-mix(in srgb, var(--primary) 14%, transparent) !important;
}

.tree-chevron-btn {
  width: 18px;
  height: 18px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border: none;
  color: var(--on-surface-variant, #c7c4d7);
  cursor: pointer;
  border-radius: 2px;
  transition: transform 0.15s ease, color 0.15s ease;
  flex-shrink: 0;
  padding: 0;
  margin-left: -2px;
}

.tree-chevron-btn:hover {
  color: var(--primary, #c0c1ff);
  background: rgba(192, 193, 255, 0.12);
}

.tree-chevron-btn--expanded {
  transform: rotate(90deg);
  color: var(--primary, #c0c1ff);
}

.thumb-box {
  position: relative;
  width: 40px;
  height: 48px;
  border-radius: var(--radius-sm, 0.25rem);
  overflow: hidden;
  background: var(--surface-container-lowest, #070d1f);
  border: 1px solid var(--outline-variant, #2e3447);
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
}

.thumb-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.thumb-placeholder {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 100%;
  height: 100%;
}

.row-select {
  flex: 1;
  min-width: 0;
  display: flex;
  padding: 0;
}

.row-info {
  flex-direction: column;
  justify-content: center;
  gap: 2px;
}

.row-more-button {
  display: none;
  flex: 0 0 44px;
  width: 44px;
  height: 44px;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: var(--radius-sm, 0.25rem);
  background: transparent;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 22px;
  line-height: 1;
  cursor: pointer;
}

.row-more-button:hover,
.row-more-button:focus-visible {
  background: var(--surface-container-high, #23293c);
  color: var(--on-surface, #dce1fb);
}

.title-primary {
  font-size: 13px;
  font-weight: 600;
  color: var(--on-surface, #dce1fb);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  line-height: 1.25;
}

.media-row--active .title-primary {
  color: var(--primary, #c0c1ff);
}

.title-sub {
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
  opacity: 0.7;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.row-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 2px;
}

.year-txt {
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
}

.spec-pills-wrap {
  display: flex;
  align-items: center;
  gap: 4px;
}

/* ── Tree Children (Non-card, Clean Branching) ────────────────────── */
.tree-children {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-left: 16px;
  padding-left: 10px;
  border-left: 1px solid var(--outline-variant, #2e3447);
  margin-top: 2px;
  margin-bottom: 6px;
}

.tree-loading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  font-size: 11px;
  color: var(--outline, #908fa0);
}

.tree-spinner {
  width: 10px;
  height: 10px;
  border: 2px solid var(--primary, #c0c1ff);
  border-top-color: transparent;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

.season-group {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.season-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 8px;
  border-radius: var(--radius-sm, 0.25rem);
  cursor: pointer;
  transition: all 0.12s ease;
  user-select: none;
}

.season-row:hover {
  background: var(--surface-container-high, #23293c);
}

.season-row--active {
  background: color-mix(in srgb, var(--primary) 14%, transparent);
}

.season-name {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 11px;
  font-weight: 700;
  color: var(--on-surface, #dce1fb);
  letter-spacing: 0.02em;
}

.season-row--active .season-name {
  color: var(--primary, #c0c1ff);
}

.season-ep-count {
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.season-counts {
  display: flex;
  align-items: center;
  gap: 6px;
}

.season-missing-badge {
  font-size: 10px;
  font-weight: 600;
  color: var(--tertiary, #ffb95f);
  background: rgba(255, 185, 95, 0.12);
  padding: 1px 5px;
  border-radius: 3px;
}

.episode-row--missing {
  cursor: default;
  opacity: 0.72;
  border-left: 2px dashed rgba(255, 185, 95, 0.35);
}

.episode-row--missing:hover {
  background: transparent;
}

.episode-code--missing {
  color: var(--tertiary, #ffb95f);
}

.missing-pill {
  font-size: 9px;
  font-weight: 600;
  color: var(--tertiary, #ffb95f);
  flex-shrink: 0;
}

.episodes-list {
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.episode-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 8px;
  border-radius: var(--radius-md, 0.5rem);
  cursor: pointer;
  transition: background-color 0.12s ease;
  user-select: none;
}

.episode-row .row-select {
  align-items: center;
  gap: 8px;
}

.episode-row:hover {
  background: var(--surface-container-high);
}

.episode-row--active {
  background: color-mix(in srgb, var(--primary) 14%, transparent) !important;
}

.episode-code {
  font-size: 10px;
  font-weight: 600;
  color: var(--primary, #c0c1ff);
  width: 48px;
  flex-shrink: 0;
}

.episode-row--active .episode-code {
  font-weight: 700;
}

.episode-title {
  flex: 1;
  min-width: 0;
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.episode-row--active .episode-title {
  color: var(--on-surface, #dce1fb);
  font-weight: 600;
}

.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.dot-ok {
  background: var(--secondary, #4edea3);
  box-shadow: 0 0 4px rgba(78, 222, 163, 0.5);
}

.dot-off {
  background: var(--outline-variant, #464554);
}

@media (max-width: 768px) {
  .row-more-button { display: flex; }
  .tree-chevron-btn { width: 44px; height: 44px; }
  .row-select, .season-row { min-height: 44px; }
  .episode-row:not(.episode-row--missing) { padding-block: 0; }
}

</style>
