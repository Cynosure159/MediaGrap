<script setup lang="ts">
import { computed } from 'vue'
import type { TVTrackingSummary, TVTrackingSeason, TVTrackingEpisode } from '@/api/types'

const props = withDefaults(defineProps<{
  tracking?: TVTrackingSummary
  labels: Record<string, string>
  refreshing?: boolean
  canRefresh?: boolean
  error?: string | null
}>(), {
  tracking: undefined,
  refreshing: false,
  canRefresh: false,
  error: null,
})

const emit = defineEmits<{
  refresh: []
}>()

const seasons = computed(() => [...(props.tracking?.seasons ?? [])].sort((a, b) => a.seasonNumber - b.seasonNumber))
const actionableCount = computed(() => seasons.value.reduce((count, season) => count + season.episodes.filter(episode =>
  episode.status === 'missing_season' || episode.status === 'missing_aired' || episode.status === 'offline' || episode.status === 'insufficient_data'
).length, 0))

function statusLabel(status: string) {
  return props.labels[`tvTrackingStatus_${status}`] || status
}

function seasonStatusLabel(season: TVTrackingSeason) {
  return statusLabel(season.status)
}

function episodeStatusClass(episode: TVTrackingEpisode) {
  return `tv-tracking-status--${episode.status}`
}

function formatDataAt(value?: string) {
  if (!value) return props.labels.tvTrackingUnknown || 'Unknown coverage'
  return (props.labels.tvTrackingDataAt || 'Data as of {time}').replace('{time}', value)
}

function seasonTitle(season: TVTrackingSeason) {
  return (props.labels.seasonFormat || 'Season {n}').replace('{n}', String(season.seasonNumber))
}

function isActionable(season: TVTrackingSeason) {
  return season.status === 'missing_season' || season.status === 'missing_aired' || season.status === 'offline' || season.status === 'insufficient_data'
}
</script>

<template>
  <section class="tv-tracking-panel" aria-live="polite">
    <header class="tv-tracking-header">
      <div>
        <span class="card-label-caps">{{ labels.tvTrackingEyebrow || 'FOLLOW-UP' }}</span>
        <h2>{{ labels.tvTrackingTitle || 'Episode coverage' }}</h2>
      </div>
      <button
        v-if="canRefresh"
        type="button"
        class="btn btn-outline tv-tracking-refresh"
        :disabled="refreshing"
        :aria-busy="refreshing ? 'true' : undefined"
        @click="emit('refresh')"
      >
        {{ refreshing ? (labels.tvTrackingRefreshing || 'Refreshing…') : (labels.tvTrackingRefresh || 'Refresh tracking') }}
      </button>
    </header>

    <div class="tv-tracking-facts">
      <span class="spec-pill font-code" :class="`tv-tracking-state--${tracking?.coverage || 'unknown'}`">
        {{ tracking?.coverage === 'known' ? (labels.tvTrackingKnown || 'Coverage known') : (labels.tvTrackingUnknown || 'Coverage unknown') }}
      </span>
      <span class="tv-tracking-data-at">{{ formatDataAt(tracking?.dataAt) }}</span>
      <span v-if="tracking?.relativePath" class="tv-tracking-path font-code" :title="tracking.relativePath">
        {{ labels.tvTrackingLocation || 'Original show' }} · {{ tracking.relativePath }}
      </span>
    </div>

    <p v-if="error || tracking?.error" class="tv-tracking-error" role="alert">{{ error || tracking?.error }}</p>

    <p v-if="!seasons.length" class="tv-tracking-empty">
      {{ labels.tvTrackingUnknown || 'No remote episode data. Coverage is unknown.' }}
    </p>
    <div v-else class="tv-tracking-seasons">
      <details v-for="season in seasons" :key="season.seasonNumber" :open="isActionable(season)">
        <summary>
          <span class="tv-tracking-season-title">{{ seasonTitle(season) }}</span>
          <span class="tv-tracking-season-status" :class="`tv-tracking-status--${season.status}`">
            {{ seasonStatusLabel(season) }}
          </span>
          <span class="tv-tracking-season-count font-code">
            {{ season.coveredCount }}/{{ season.remoteEpisodeCount }}
          </span>
        </summary>
        <ul class="tv-tracking-episodes">
          <li v-for="episode in season.episodes" :key="`${episode.seasonNumber}:${episode.episodeNumber}`">
            <span class="tv-tracking-code font-code">{{ episode.code }}</span>
            <span class="tv-tracking-episode-title">{{ episode.title || episode.code }}</span>
            <span v-if="episode.airDate" class="tv-tracking-air-date font-code">{{ episode.airDate }}</span>
            <span class="tv-tracking-episode-status" :class="episodeStatusClass(episode)">{{ statusLabel(episode.status) }}</span>
          </li>
        </ul>
      </details>
    </div>

    <span v-if="actionableCount" class="sr-only">{{ actionableCount }}</span>
  </section>
</template>

<style scoped>
.tv-tracking-panel {
  margin: 0 24px 20px;
  padding: 14px 16px;
  background: var(--surface-container, #191f31);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
}

.tv-tracking-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.tv-tracking-header h2 {
  margin: 2px 0 0;
  font-size: 14px;
  color: var(--on-surface, #dce1fb);
}

.tv-tracking-refresh {
  flex: none;
}

.tv-tracking-facts {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
  color: var(--outline, #aeb4d4);
  font-size: 11px;
}

.tv-tracking-path {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tv-tracking-data-at {
  color: var(--on-surface-variant, #b9bfdc);
}

.tv-tracking-error {
  margin: 10px 0 0;
  color: var(--error, #ffb4ab);
  font-size: 12px;
}

.tv-tracking-empty {
  margin: 12px 0 0;
  color: var(--outline, #aeb4d4);
  font-size: 12px;
}

.tv-tracking-seasons {
  display: grid;
  gap: 6px;
  margin-top: 12px;
}

.tv-tracking-seasons details {
  border-top: 1px solid var(--border-subtle, #2e3447);
  padding-top: 6px;
}

.tv-tracking-seasons summary {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  list-style: none;
  font-size: 12px;
}

.tv-tracking-seasons summary::-webkit-details-marker { display: none; }
.tv-tracking-season-title { flex: 1; color: var(--on-surface, #dce1fb); }
.tv-tracking-season-status,
.tv-tracking-episode-status { font-size: 11px; }
.tv-tracking-season-count { color: var(--outline, #aeb4d4); }

.tv-tracking-episodes {
  display: grid;
  gap: 4px;
  margin: 8px 0 2px;
  padding: 0 0 0 14px;
  list-style: none;
}

.tv-tracking-episodes li {
  display: grid;
  grid-template-columns: 62px minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 8px;
  min-height: 24px;
  font-size: 11px;
}

.tv-tracking-code { color: var(--primary, #c0c1ff); }
.tv-tracking-episode-title { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tv-tracking-air-date { color: var(--outline, #aeb4d4); }
.tv-tracking-status--missing_season,
.tv-tracking-status--missing_aired { color: var(--error, #ffb4ab); }
.tv-tracking-status--offline { color: var(--warning, #f6bd60); }
.tv-tracking-status--insufficient_data,
.tv-tracking-status--unknown { color: var(--outline, #aeb4d4); }
.tv-tracking-status--unaired { color: var(--outline, #aeb4d4); }
.tv-tracking-status--special { color: var(--secondary, #b7c7ff); }
.tv-tracking-status--covered,
.tv-tracking-status--complete { color: var(--success, #9bd6b0); }

@media (max-width: 760px) {
  .tv-tracking-panel { margin-inline: 14px; padding: 12px; }
  .tv-tracking-header { align-items: flex-start; }
  .tv-tracking-refresh { min-height: 40px; }
  .tv-tracking-episodes li { grid-template-columns: 58px minmax(0, 1fr) auto; }
  .tv-tracking-air-date { display: none; }
}
</style>
