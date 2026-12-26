<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import * as api from '@/api/library'

const props = defineProps<{
  source: api.Source
  csrfToken: string
  labels: Record<string, string>
}>()

const candidates = ref<api.TVDiscoveryCandidate[]>([])
const isLoading = ref(false)
const error = ref('')
const showTitles = reactive<Record<string, string>>({})
type DiscoveryGroup = { key: string; items: api.TVDiscoveryCandidate[]; showPath: string; seasonNumber: number; ambiguous: boolean; state: 'pending' | 'confirmed' }

const groups = computed(() => {
  const grouped = new Map<string, api.TVDiscoveryCandidate[]>()
  for (const item of candidates.value.filter(item => item.state === 'pending' || item.state === 'confirmed')) {
    const key = `${item.showPath}|${item.seasonNumber}`
    const group = grouped.get(key) || []
    group.push(item)
    grouped.set(key, group)
  }
  return [...grouped.entries()].map(([key, items]) => ({
    key,
    items,
    showPath: items[0].showPath,
    seasonNumber: items[0].seasonNumber,
    ambiguous: items.some(item => item.ambiguous),
    state: (items.some(item => item.state === 'pending') ? 'pending' : 'confirmed') as DiscoveryGroup['state'],
  }))
})

async function load() {
  isLoading.value = true
  error.value = ''
  try {
    const items = (await api.tvDiscovery(props.source.id)).items
    for (const item of items) {
      if (item.state === 'pending' || item.state === 'confirmed') {
        const key = `${item.showPath}|${item.seasonNumber}`
        if (!showTitles[key]) showTitles[key] = item.showTitle
      }
    }
    candidates.value = items
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : (props.labels.discoveryLoadFailed || 'Unable to load TV candidates')
  } finally {
    isLoading.value = false
  }
}

async function confirm(group: DiscoveryGroup, reassign = false) {
  const showTitle = (showTitles[group.key] || '').trim()
  if (!showTitle) return
  error.value = ''
  try {
    const payload = { mediaItemIds: group.items.map(item => item.mediaItemId), showPath: group.showPath, showTitle, seasonNumber: group.seasonNumber }
    candidates.value = (reassign ? await api.reassignTVDiscovery(props.csrfToken, props.source.id, payload) : await api.confirmTVDiscovery(props.csrfToken, props.source.id, payload)).items
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : (props.labels.discoverySaveFailed || 'Unable to save TV assignment')
  }
}

async function revoke(group: DiscoveryGroup) {
  error.value = ''
  try {
    candidates.value = (await api.revokeTVDiscovery(props.csrfToken, props.source.id, group.items.map(item => item.mediaItemId))).items
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : (props.labels.discoverySaveFailed || 'Unable to revoke TV assignment')
  }
}

onMounted(load)
watch(() => props.source.id, load)
</script>

<template>
  <section class="discovery-panel" :aria-label="labels.tvDiscovery || 'TV discovery'">
    <div class="discovery-header">
      <div>
        <strong>{{ labels.tvDiscovery || 'TV discovery candidates' }}</strong>
        <span class="discovery-note">{{ source.writable ? (labels.discoveryWritable || 'Library can be written') : (labels.discoveryReadOnly || 'Read-only mount · scanning and review remain available') }}</span>
      </div>
      <button type="button" class="btn btn-ghost btn-sm" :disabled="isLoading" @click="load">{{ labels.refresh || 'Refresh' }}</button>
    </div>
    <p v-if="error" class="discovery-error" role="alert">{{ error }}</p>
    <p v-else-if="isLoading" class="discovery-empty">{{ labels.loading || 'Loading…' }}</p>
    <p v-else-if="groups.length === 0" class="discovery-empty">{{ labels.discoveryEmpty || 'No TV candidates need review.' }}</p>
    <div v-else class="discovery-groups">
      <article v-for="group in groups" :key="group.key" class="discovery-group">
        <div class="discovery-group__heading">
          <div>
            <span class="spec-pill">{{ labels.season || 'Season' }} {{ String(group.seasonNumber).padStart(2, '0') }}</span>
            <span v-if="group.ambiguous" class="spec-pill discovery-ambiguous">{{ labels.discoveryAmbiguous || 'Multiple shows in one directory' }}</span>
          </div>
          <span class="discovery-count">{{ group.items.length }} {{ labels.episodes || 'episodes' }}</span>
        </div>
        <div class="discovery-path">{{ group.items[0].relativePath }}</div>
        <div class="discovery-episodes">
          <span v-for="item in group.items" :key="item.mediaItemId" class="spec-pill"><code>{{ item.relativePath }}</code> · E{{ String(item.episodeStart).padStart(2, '0') }}</span>
        </div>
        <div class="discovery-actions">
          <input v-model="showTitles[group.key]" class="discovery-title" :aria-label="labels.discoveryShowName || 'Show name'" :placeholder="labels.discoveryShowName || 'Show name'" />
          <button v-if="group.state === 'pending'" type="button" class="btn btn-primary btn-sm" @click="confirm(group)">{{ labels.discoveryConfirmSeason || 'Confirm season' }}</button>
          <button type="button" class="btn btn-outline btn-sm" @click="confirm(group, true)">{{ labels.discoveryReassign || 'Reassign' }}</button>
          <button type="button" class="btn btn-ghost btn-sm" @click="revoke(group)">{{ labels.discoveryRevoke || 'Revoke' }}</button>
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.discovery-panel { margin: 8px 0 12px 4px; padding: 12px 14px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-md, .375rem); background: var(--surface-container-lowest, #070d1f); }
.discovery-header, .discovery-group__heading, .discovery-actions { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.discovery-header strong { color: var(--on-surface, #dce1fb); font-size: 12px; }
.discovery-note, .discovery-count { display: block; margin-top: 3px; color: var(--outline, #908fa0); font-size: 10px; }
.discovery-groups { display: flex; flex-direction: column; gap: 10px; margin-top: 10px; }
.discovery-group { padding: 10px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, .25rem); background: var(--surface-container-low, #151b2d); }
.discovery-path { margin-top: 6px; color: var(--outline, #908fa0); font: 11px var(--font-code, monospace); overflow-wrap: anywhere; }
.discovery-episodes { display: flex; flex-wrap: wrap; gap: 5px; margin-top: 7px; }
.discovery-episodes code { font: 10px var(--font-code, monospace); overflow-wrap: anywhere; }
.discovery-ambiguous { color: var(--tertiary, #ffb95e); }
.discovery-title { min-width: 150px; height: 30px; padding: 0 8px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, .25rem); background: var(--surface-container, #191f31); color: var(--on-surface, #dce1fb); }
.discovery-empty, .discovery-error { margin: 10px 0 0; color: var(--outline, #908fa0); font-size: 11px; }
.discovery-error { color: var(--error, #ff6b81); }
</style>
