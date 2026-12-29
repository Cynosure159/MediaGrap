<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute, useRouter, type LocationQueryRaw } from 'vue-router'
import LibraryWorkspace from './LibraryWorkspace.vue'
import type { CatalogOptions, TVSelection } from '@/api/library'
import {
  movieRouteQuery,
  parseCatalogRouteState,
  parseInspectorTab,
  parsePositiveQueryId,
  parseTVSelection,
  tvRouteQuery,
  type InspectorTab,
} from '@/router'

defineOptions({ inheritAttrs: false })

const props = defineProps<{
  mediaKind: 'movies' | 'shows'
  csrfToken: string
  username: string
  labels: Record<string, string>
}>()

const emit = defineEmits<{
  toggleLocale: []
}>()

const route = useRoute()
const router = useRouter()
const routeName = computed(() => route.name === 'shows' ? 'shows' : 'movies')

const movieId = computed(() => routeName.value === 'movies' ? parsePositiveQueryId(route.query, 'movie') : null)
const tvSelection = computed(() => routeName.value === 'shows' ? parseTVSelection(route.query) : null)
const activeTab = computed(() => parseInspectorTab(route.query))
const catalogState = computed(() => parseCatalogRouteState(route.query))
const todoWorkItemId = computed(() => parsePositiveQueryId(route.query, 'todo'))
const todoScanId = computed(() => parsePositiveQueryId(route.query, 'todoScan'))
const todoSourceId = computed(() => parsePositiveQueryId(route.query, 'todoSource'))
const todoReason = computed(() => {
  const value = route.query.todoReason
  const first = Array.isArray(value) ? value[0] : value
  return first ? String(first) : undefined
})
const todoChangeType = computed(() => {
  const value = route.query.todoChange
  const first = Array.isArray(value) ? value[0] : value
  return first ? String(first) : undefined
})

function canonicalQuery(tab = activeTab.value, catalog = catalogState.value): LocationQueryRaw {
  const base = routeName.value === 'movies'
    ? movieRouteQuery(movieId.value, tab, catalog)
    : tvRouteQuery(tvSelection.value, tab, catalog)
  for (const key of ['todo', 'todoScan', 'todoSource', 'todoChange', 'todoReason']) {
    const value = route.query[key]
    if (value !== undefined && value !== null) base[key] = Array.isArray(value) ? value[0] : value
  }
  return base
}

function canonicalizeQuery() {
  const target = router.resolve({ name: routeName.value, query: canonicalQuery() })
  if (target.fullPath !== route.fullPath) void router.replace(target)
}

watch(() => route.fullPath, canonicalizeQuery, { immediate: true })

function selectMovie(id: number, tab?: InspectorTab) {
  void router.push({ name: 'movies', query: movieRouteQuery(id, tab, catalogState.value) })
}

function selectTV(selection: TVSelection, tab?: InspectorTab) {
  void router.push({ name: 'shows', query: tvRouteQuery(selection, tab, catalogState.value) })
}

function selectTab(tab: InspectorTab) {
  if (movieId.value === null && !tvSelection.value) return
  void router.push({ name: routeName.value, query: canonicalQuery(tab) })
}

function closeSelection() {
  const query = routeName.value === 'movies'
    ? movieRouteQuery(null, 'overview', catalogState.value)
    : tvRouteQuery(null, 'overview', catalogState.value)
  void router.push({ name: routeName.value, query })
}

function updateCatalog(query: string, options?: CatalogOptions) {
  void router.push({ name: routeName.value, query: canonicalQuery(activeTab.value, { query, ...options }) })
}
</script>

<template>
  <LibraryWorkspace
    :media-kind="props.mediaKind"
    :csrf-token="props.csrfToken"
    :username="props.username"
    :labels="props.labels"
    :selected-movie-id="movieId"
    :selected-tv-selection="tvSelection"
    :active-tab="activeTab"
    :catalog-query="catalogState.query"
    :catalog-options="{ filter: catalogState.filter, sort: catalogState.sort }"
    :todo-work-item-id="todoWorkItemId"
    :todo-scan-id="todoScanId"
    :todo-source-id="todoSourceId"
    :todo-change-type="todoChangeType"
    :todo-reason="todoReason"
    @select-movie="selectMovie"
    @select-tv-selection="selectTV"
    @select-tab="selectTab"
    @close-selection="closeSelection"
    @catalog-change="updateCatalog"
    @toggle-locale="emit('toggleLocale')"
  />
</template>
