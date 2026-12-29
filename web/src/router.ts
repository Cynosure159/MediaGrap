import {
  createRouter,
  createWebHistory,
  type LocationQuery,
  type LocationQueryRaw,
} from 'vue-router'
import LibraryRouteView from '@/components/library/LibraryRouteView.vue'
import OperationsRouteView from '@/components/operations/OperationsRouteView.vue'
import SettingsRouteView from '@/components/settings/SettingsRouteView.vue'
import type { CatalogOptions, TVSelection } from '@/api/library'

export type MainSection = 'movies' | 'shows' | 'jobs' | 'settings'
export type InspectorTab = 'overview' | 'artwork' | 'cast' | 'nfo' | 'files'
export type CatalogRouteState = CatalogOptions & { query?: string }

const inspectorTabs: readonly InspectorTab[] = ['overview', 'artwork', 'cast', 'nfo', 'files']
type Query = LocationQuery | LocationQueryRaw

function queryValue(query: Query, key: string): string | undefined {
  const value = query[key]
  const first = Array.isArray(value) ? value[0] : value
  if (first === null || first === undefined) return undefined
  return String(first)
}

function parseInteger(value: string | undefined, minimum: number): number | null {
  if (!value || !/^\d+$/.test(value)) return null
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) && parsed >= minimum ? parsed : null
}

export function parsePositiveQueryId(query: Query, key: string): number | null {
  return parseInteger(queryValue(query, key), 1)
}

export function parseSeasonQuery(query: Query): number | null {
  return parseInteger(queryValue(query, 'season'), 0)
}

export function parseInspectorTab(query: Query): InspectorTab {
  const value = queryValue(query, 'tab')
  return inspectorTabs.includes(value as InspectorTab) ? value as InspectorTab : 'overview'
}

export function parseTVSelection(query: Query): TVSelection | null {
  const showId = parsePositiveQueryId(query, 'show')
  if (showId === null) return null

  const seasonNumber = parseSeasonQuery(query)
  const episodeId = parsePositiveQueryId(query, 'episode')
  if (episodeId !== null && seasonNumber !== null) {
    return { kind: 'episode', showId, seasonNumber, episodeId }
  }
  if (seasonNumber !== null) return { kind: 'season', showId, seasonNumber }
  return { kind: 'show', showId }
}

function addTab(query: LocationQueryRaw, tab: InspectorTab): LocationQueryRaw {
  if (tab !== 'overview') query.tab = tab
  return query
}

function addCatalogState(query: LocationQueryRaw, state?: CatalogRouteState): LocationQueryRaw {
  const value = state?.query?.trim()
  if (value) query.q = value
  if (state?.filter && state.filter !== 'all') query.filter = state.filter
  if (state?.sort && state.sort !== 'title') query.sort = state.sort
  return query
}

export function parseCatalogRouteState(query: Query): CatalogRouteState {
  const state: CatalogRouteState = {}
  const value = queryValue(query, 'q')?.trim()
  if (value) state.query = value
  const filter = queryValue(query, 'filter')?.trim()
  if (filter) state.filter = filter
  const sort = queryValue(query, 'sort')?.trim()
  if (sort) state.sort = sort
  return state
}

export function movieRouteQuery(movieId: number | null, tab: InspectorTab = 'overview', state?: CatalogRouteState): LocationQueryRaw {
  const query: LocationQueryRaw = movieId === null ? {} : { movie: String(movieId) }
  addCatalogState(query, state)
  return movieId === null ? query : addTab(query, tab)
}

export function tvRouteQuery(selection: TVSelection | null, tab: InspectorTab = 'overview', state?: CatalogRouteState): LocationQueryRaw {
  const query: LocationQueryRaw = selection ? { show: String(selection.showId) } : {}
  if (!selection) return addCatalogState(query, state)
  if (selection.kind === 'season' || selection.kind === 'episode') query.season = String(selection.seasonNumber)
  if (selection.kind === 'episode') query.episode = String(selection.episodeId)
  addCatalogState(query, state)
  return addTab(query, tab)
}

export const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    { path: '/', redirect: { name: 'movies' } },
    { path: '/movies', name: 'movies', component: LibraryRouteView, props: { mediaKind: 'movies' }, meta: { section: 'movies' } },
    { path: '/shows', name: 'shows', component: LibraryRouteView, props: { mediaKind: 'shows' }, meta: { section: 'shows' } },
    { path: '/jobs', name: 'jobs', component: OperationsRouteView, meta: { section: 'jobs' } },
    { path: '/settings', name: 'settings', component: SettingsRouteView, meta: { section: 'settings' } },
    // Keep old bookmarks usable after Sources was folded into Settings.
    { path: '/sources', redirect: '/settings' },
    { path: '/:pathMatch(.*)*', redirect: '/movies' },
  ],
})
