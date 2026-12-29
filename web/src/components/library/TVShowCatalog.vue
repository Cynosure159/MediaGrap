<script setup lang="ts">
import { computed, nextTick, shallowReactive, shallowRef, watch } from 'vue'
import * as api from '@/api/library'
import type { CatalogOptions, Job, TVSelection, TVShow, TVShowDetail } from '@/api/library'
import TVShowTreeItem from './TVShowTreeItem.vue'
import { useDismissiblePopover } from '@/composables/useDismissiblePopover'
import { directWriteLabel } from '@/composables/autoScrapeMatch'
import { useCatalogSort, showSorts } from '@/composables/catalogSort'
import { requestTVShowDetail } from '@/composables/tvShowDetailRequest'
import SearchBar from '@/components/common/SearchBar.vue'
import CatalogContextMenu, { type ContextMenuItem } from './CatalogContextMenu.vue'
import CatalogActiveJobBanner from './CatalogActiveJobBanner.vue'

const props = defineProps<{
  items: TVShow[]
  selected: TVSelection | null
  activeJob: Job | undefined
  scanning?: boolean
  queuedCount?: number
  activeJobCount?: number
  labels: Record<string, string>
  initialQuery?: string
  initialOptions?: CatalogOptions
}>()

const emit = defineEmits<{
  search: [query: string, options?: CatalogOptions]
  select: [selection: TVSelection]
  openTab: [selection: TVSelection, tab: 'overview' | 'artwork' | 'files']
  scrapeShow: [show: TVShow]
  autoScrapeShow: [show: TVShow]
  deleteShow: [showId: number]
  deleteEpisode: [episodeId: number, showId: number]
  copyPath: [path: string]
  scan: []
}>()

const listElement = shallowRef<HTMLElement | null>(null)

const query = shallowRef('')
const expandedShowIds = shallowReactive(new Set<number>())
const detailsByShowId = shallowReactive(new Map<number, TVShowDetail>())
const loadingShowIds = shallowReactive(new Set<number>())

type FilterType = 'all' | 'multi_season'
const filterMode = shallowRef<FilterType>('all')
const sortLabels = { title: 'sortTitle', year: 'sortYear', seasons: 'sortSeasons', addedNewest: 'sortAddedNewest', addedOldest: 'sortAddedOldest', latestUpdate: 'sortLatestUpdate' }
const sortMode = useCatalogSort('shows', showSorts)
const { open: showFilterMenu, container: filterDropdownRef } = useDismissiblePopover()

if (props.initialQuery !== undefined) query.value = props.initialQuery
if (props.initialOptions?.filter === 'multi_season') filterMode.value = 'multi_season'
if (props.initialOptions?.sort && showSorts.includes(props.initialOptions.sort as typeof showSorts[number])) {
  sortMode.value = props.initialOptions.sort as typeof showSorts[number]
}

watch(() => props.initialQuery, value => {
  const next = value ?? ''
  if (next !== query.value) query.value = next
})
watch(() => props.initialOptions, value => {
  const nextFilter = value?.filter === 'multi_season' ? 'multi_season' : 'all'
  if (nextFilter !== filterMode.value) filterMode.value = nextFilter
  if (value?.sort && showSorts.includes(value.sort as typeof showSorts[number]) && value.sort !== sortMode.value) {
    sortMode.value = value.sort as typeof showSorts[number]
  }
}, { deep: true })
watch([filterMode, sortMode], () => {
  emit('search', query.value, { filter: filterMode.value, sort: sortMode.value })
})

const isFilterActive = computed(() => filterMode.value !== 'all' || sortMode.value !== 'title')

const filteredItems = computed(() => {
  const normalized = query.value.trim().toLowerCase()
  let list = props.items

  if (normalized) {
    list = list.filter(show =>
      (show.title || '').toLowerCase().includes(normalized) ||
      (show.originalTitle || '').toLowerCase().includes(normalized) ||
      (show.providerId || '').toLowerCase().includes(normalized) ||
      (show.tvdbId || '').toLowerCase().includes(normalized) ||
      (show.imdbId || '').toLowerCase().includes(normalized) ||
      String(show.year ?? show.yearHint ?? '').includes(normalized) ||
      show.titleHint.toLowerCase().includes(normalized) ||
      show.relativePath.toLowerCase().includes(normalized)
    )
  }

  if (filterMode.value === 'multi_season') {
    list = list.filter(show => show.seasonCount > 1)
  }

  const mode = sortMode.value
  if (mode === 'addedNewest' || mode === 'addedOldest') {
    const direction = mode === 'addedNewest' ? -1 : 1
    return [...list].sort((a, b) => direction * ((a.addedAt ?? '').localeCompare(b.addedAt ?? '') || a.id - b.id))
  }
  if (mode === 'latestUpdate') {
    return [...list].sort((a, b) => (b.latestAirDate ?? '').localeCompare(a.latestAirDate ?? '') || a.id - b.id)
  }
  if (sortMode.value === 'year') {
    return [...list].sort((a, b) => (b.year ?? b.yearHint ?? 0) - (a.year ?? a.yearHint ?? 0))
  }
  if (sortMode.value === 'seasons') {
    return [...list].sort((a, b) => b.seasonCount - a.seasonCount)
  }
  return [...list].sort((a, b) => (a.title || a.titleHint || '').localeCompare(b.title || b.titleHint || ''))
})



let detailGeneration = 0
watch(() => props.items, () => {
  detailGeneration++
  detailsByShowId.clear()
  loadingShowIds.clear()
  for (const show of props.items) {
    if (expandedShowIds.has(show.id)) void ensureShowExpanded(show.id)
  }
})

async function ensureShowExpanded(showId: number) {
  expandedShowIds.add(showId)
  if (detailsByShowId.has(showId) || loadingShowIds.has(showId)) return
  loadingShowIds.add(showId)
  const generation = detailGeneration
  try {
    const detail = await requestTVShowDetail(showId, undefined, 'catalog')
    if (generation === detailGeneration) detailsByShowId.set(showId, detail)
  } catch {
    // The inspector owns the visible error state for a stale/deleted URL selection.
  } finally {
    if (generation === detailGeneration) loadingShowIds.delete(showId)
  }
}

async function toggleShow(showId: number) {
  if (expandedShowIds.has(showId)) {
    expandedShowIds.delete(showId)
    return
  }
  await ensureShowExpanded(showId)
}

let lastScrolledKey: string | null = null

function selectionKey(selection: TVSelection | null): string | null {
  if (!selection) return null
  if (selection.kind === 'episode') return `episode:${selection.showId}:${selection.seasonNumber}:${selection.episodeId}`
  if (selection.kind === 'season') return `season:${selection.showId}:${selection.seasonNumber}`
  return `show:${selection.showId}`
}

watch(
  () => selectionKey(props.selected),
  () => {
    const selection = props.selected
    if (!selection) {
      lastScrolledKey = null
      return
    }
    void ensureShowExpanded(selection.showId).then(() => {
      void nextTick(scrollToActiveItem)
    })
  },
  { immediate: true },
)

function scrollToActiveItem() {
  const key = selectionKey(props.selected)
  if (!listElement.value || !key) return
  // Find the active element within the tree list
  const activeEl = listElement.value.querySelector(
    '.media-row--active, .season-row--active, .episode-row--active'
  ) as HTMLElement | null
  if (!activeEl) return
  lastScrolledKey = key

  const container = listElement.value
  const targetTop = activeEl.offsetTop
  const targetBottom = targetTop + activeEl.offsetHeight

  if (targetTop < container.scrollTop || targetBottom > container.scrollTop + container.clientHeight) {
    const desired = Math.max(
      0,
      targetTop - Math.floor(container.clientHeight / 2) + Math.floor(activeEl.offsetHeight / 2)
    )
    container.scrollTop = desired
  }
}

function onListKeydown(event: KeyboardEvent) {
  const target = event.target
  if (!(target instanceof HTMLElement)) return
  const row = target.closest<HTMLElement>('.media-row, .season-row, .episode-row')
  if (!row || !listElement.value?.contains(row)) return
  if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp' && event.key !== 'Home' && event.key !== 'End') return
  const rows = [...(listElement.value?.querySelectorAll<HTMLElement>('.media-row, .season-row, .episode-row') ?? [])]
    .filter(row => !row.classList.contains('episode-row--missing'))
  const index = rows.indexOf(row)
  if (index < 0) return
  let nextIndex = index
  if (event.key === 'ArrowDown') nextIndex = Math.min(rows.length - 1, index + 1)
  if (event.key === 'ArrowUp') nextIndex = Math.max(0, index - 1)
  if (event.key === 'Home') nextIndex = 0
  if (event.key === 'End') nextIndex = rows.length - 1
  if (nextIndex === index) return
  event.preventDefault()
  const next = rows[nextIndex]
  if (!next) return
  const button = next.querySelector<HTMLButtonElement>('.row-select') ?? next
  button.focus()
  button.click()
}

watch(() => props.items, async () => {
  const key = selectionKey(props.selected)
  if (!key || key === lastScrolledKey) return
  await nextTick()
  scrollToActiveItem()
})

type TVContextTarget =
  | { kind: 'show'; show: TVShow }
  | { kind: 'episode'; show: TVShow; episode: api.TVEpisode }

const contextMenu = shallowRef<{ x: number; y: number; target: TVContextTarget } | null>(null)
const contextTarget = computed(() => {
  const target = contextMenu.value?.target
  if (target?.kind !== 'show') return target
  const show = props.items.find(item => item.id === target.show.id)
  return show && { kind: 'show' as const, show }
})
const contextMenuItems = computed<ContextMenuItem[]>(() => {
  const target = contextTarget.value
  if (!target) return []
  if (target.kind === 'show') {
    const isExpanded = expandedShowIds.has(target.show.id)
    return [
      { id: 'autoScrapeShow', label: props.labels.contextAutoScrape || 'Auto-scrape', hint: directWriteLabel(props.labels, target.show) },
      { id: 'scrapeShow', label: props.labels.contextScrape || 'Scrape' },
      { id: 'overview', label: props.labels.contextOpenOverview || 'Open overview', dividerBefore: true },
      { id: 'toggle', label: isExpanded ? (props.labels.contextCollapseSeasons || 'Collapse seasons') : (props.labels.contextExpandSeasons || 'Expand seasons') },
      { id: 'artwork', label: props.labels.contextOpenArtwork || 'Artwork' },
      { id: 'files', label: props.labels.contextOpenFiles || 'File audit & rename' },
      { id: 'copyPath', label: props.labels.contextCopyPath || 'Copy relative path' },
      {
        id: 'deleteShow',
        label: props.labels.contextRemoveIndex || 'Remove from library',
        danger: true,
        dividerBefore: true,
        confirmLabel: props.labels.contextRemoveConfirm || 'Confirm remove (DB only)',
        confirmHint: props.labels.contextRemoveHint || 'Removes only the database index; disk files stay untouched.',
      },
    ]
  }
  return [
    { id: 'overview', label: props.labels.contextOpenOverview || 'Open overview' },
    { id: 'files', label: props.labels.contextOpenFiles || 'File audit & rename' },
    { id: 'copyPath', label: props.labels.contextCopyPath || 'Copy relative path' },
    {
      id: 'deleteEpisode',
      label: props.labels.contextRemoveIndex || 'Remove from library',
      danger: true,
      dividerBefore: true,
      confirmLabel: props.labels.contextRemoveConfirm || 'Confirm remove (DB only)',
      confirmHint: props.labels.contextRemoveHint || 'Removes only the database index; disk files stay untouched.',
    },
  ]
})

function openContextMenu(event: MouseEvent, target: TVContextTarget) {
  contextMenu.value = { x: event.clientX, y: event.clientY, target }
}

function openMoreMenu(event: MouseEvent, target: TVContextTarget) {
  const element = event.currentTarget as HTMLElement | null
  const rect = element?.getBoundingClientRect()
  contextMenu.value = {
    x: rect?.right ?? event.clientX,
    y: rect?.bottom ?? event.clientY,
    target,
  }
}

function handleContextAction(actionId: string) {
  const target = contextTarget.value
  if (!target) return
  if (target.kind === 'show') {
    const sel: TVSelection = { kind: 'show', showId: target.show.id }
    if (actionId === 'scrapeShow') emit('scrapeShow', target.show)
    else if (actionId === 'autoScrapeShow') emit('autoScrapeShow', target.show)
    else if (actionId === 'overview' || actionId === 'artwork' || actionId === 'files') emit('openTab', sel, actionId)
    else if (actionId === 'toggle') void toggleShow(target.show.id)
    else if (actionId === 'copyPath') emit('copyPath', target.show.relativePath)
    else if (actionId === 'deleteShow') emit('deleteShow', target.show.id)
    return
  }
  const epSel: TVSelection = {
    kind: 'episode',
    showId: target.show.id,
    seasonNumber: target.episode.seasonNumber,
    episodeId: target.episode.id,
  }
  if (actionId === 'overview' || actionId === 'files') emit('openTab', epSel, actionId)
  else if (actionId === 'copyPath') emit('copyPath', target.episode.relativePath)
  else if (actionId === 'deleteEpisode') emit('deleteEpisode', target.episode.id, target.show.id)
}
</script>

<template>
  <aside class="catalog-panel" :aria-label="labels.tvShowList || 'TV show list'">
    <!-- Header with Search and Stats -->
    <div class="catalog-header">
      <!-- Search Input -->
      <SearchBar
        v-model="query"
        :placeholder="labels.searchShows || 'Search title, original title, year, ID or path…'"
        @search="emit('search', query)"
      />

      <!-- Count & Actions Bar -->
      <div class="catalog-toolbar">
        <div class="catalog-stats">
          <span class="count-main">{{ filteredItems.length }} {{ labels.tvShows || '电视剧' }}</span>
        </div>
        <div class="toolbar-actions">
          <!-- Filter Menu Trigger -->
          <div ref="filterDropdownRef" class="filter-dropdown-wrap">
            <button
              class="icon-action-btn"
              :class="{ active: isFilterActive || showFilterMenu }"
              :title="labels.filterByStatus || 'Filter'"
              type="button"
              @click.stop="showFilterMenu = !showFilterMenu"
            >
              <svg viewBox="0 0 24 24" fill="currentColor" width="15" height="15">
                <path d="M10 18h4v-2h-4v2zM3 6v2h18V6H3zm3 7h12v-2H6v2z"/>
              </svg>
              <span v-if="isFilterActive" class="active-dot"></span>
            </button>

            <!-- Dropdown Popover with Animation -->
            <Transition name="dropdown-fade">
              <div v-if="showFilterMenu" class="filter-popover" @click.stop>
                <div class="popover-section">
                  <span class="popover-label">{{ labels.filterByStatus || 'Filter' }}</span>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === 'all' }"
                    @click="filterMode = 'all'; showFilterMenu = false"
                  >
                    <span>{{ labels.filterAll || 'All' }}</span>
                    <span class="popover-count font-code">{{ items.length }}</span>
                  </button>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === 'multi_season' }"
                    @click="filterMode = 'multi_season'; showFilterMenu = false"
                  >
                    <span>多季剧集</span>
                  </button>
                </div>

                <div class="popover-divider"></div>

                <div class="popover-section">
                  <span class="popover-label">{{ labels.sortMovies || 'Sort by' }}</span>
                  <button v-for="choice in showSorts" :key="choice" type="button" class="popover-item"
                    :class="{ active: sortMode === choice }" :aria-pressed="sortMode === choice" @click="sortMode = choice; showFilterMenu = false">
                    <span>{{ labels[sortLabels[choice]] }}</span>
                    <svg v-if="sortMode === choice" class="check-icon" viewBox="0 0 24 24" fill="currentColor" width="12" height="12">
                      <path d="M9 16.17L4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z"/>
                    </svg>
                  </button>
                </div>
              </div>
            </Transition>
          </div>

          <button
            class="icon-action-btn"
            :class="{ active: scanning, scanning }"
            :title="scanning ? (labels.scanningLibrary || 'Scanning library…') : (labels.refresh || 'Scan Library')"
            :disabled="scanning"
            :aria-busy="scanning"
            type="button"
            @click="emit('scan')"
          >
            <svg viewBox="0 0 24 24" fill="currentColor" width="15" height="15">
              <path d="M12 4V1L8 5l4 4V6c3.31 0 6 2.69 6 6 0 1.01-.25 1.97-.7 2.8l1.46 1.46C19.54 15.03 20 13.57 20 12c0-4.42-3.58-8-8-8zm0 14c-3.31 0-6-2.69-6-6 0-1.01.25-1.97.7-2.8L5.24 7.74C4.46 8.97 4 10.43 4 12c0 4.42 3.58 8 8 8v3l4-4-4-4v3z"/>
            </svg>
          </button>
        </div>
      </div>
    </div>

    <!-- Active Job Banner -->
    <CatalogActiveJobBanner
      :job="activeJob"
      :labels="labels"
      :queued-count="queuedCount"
      :active-count="activeJobCount"
    />

    <!-- TV Shows List / Tree -->
    <div ref="listElement" class="catalog-list" @keydown="onListKeydown">
      <TVShowTreeItem
        v-for="show in filteredItems"
        :key="show.id"
        :show="show"
        :detail="detailsByShowId.get(show.id)"
        :expanded="expandedShowIds.has(show.id)"
        :selected="selected"
        :labels="labels"
        @toggle="toggleShow"
        @select="emit('select', $event)"
        @contextmenu="openContextMenu"
        @more="openMoreMenu"
      />
      <div v-if="filteredItems.length === 0" class="catalog-empty">
        <p>{{ labels.noShows || 'No TV shows found.' }}</p>
      </div>
    </div>

    <CatalogContextMenu
      :open="contextMenu !== null"
      :x="contextMenu?.x ?? 0"
      :y="contextMenu?.y ?? 0"
      :items="contextMenuItems"
      @close="contextMenu = null"
      @action="handleContextAction"
    />
  </aside>
</template>

<style scoped>
.catalog-panel {
  width: var(--catalog-width, 320px);
  min-width: var(--catalog-width, 320px);
  height: 100%;
  background: var(--surface-container, #191f31);
  border-right: 1px solid var(--outline-variant, #2e3447);
  display: flex;
  flex-direction: column;
  flex-shrink: 0;
  z-index: 40;
}

.catalog-header {
  padding: 10px 12px;
  border-bottom: 1px solid var(--outline-variant, #2e3447);
  background: var(--surface-base, #0c1324);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.catalog-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.catalog-stats {
  display: flex;
  align-items: baseline;
  gap: 6px;
}

.count-main {
  font-size: 13px;
  font-weight: 600;
  color: var(--on-surface, #dce1fb);
}

.toolbar-actions {
  display: flex;
  gap: 4px;
}

.filter-dropdown-wrap {
  position: relative;
  display: inline-flex;
}

.icon-action-btn {
  position: relative;
  width: 28px;
  height: 28px;
  border-radius: var(--radius-sm, 0.25rem);
  background: transparent;
  border: 1px solid transparent;
  color: var(--on-surface-variant, #c7c4d7);
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: all 0.15s ease;
}

.icon-action-btn:hover {
  background: var(--surface-container-high, #23293c);
  color: var(--on-surface, #dce1fb);
}

.icon-action-btn.active {
  background: var(--surface-container-high, #23293c);
  color: var(--primary, #c0c1ff);
  border-color: var(--primary, #c0c1ff);
}

.icon-action-btn:disabled {
  cursor: default;
  opacity: 0.75;
}

.icon-action-btn:disabled:hover {
  background: transparent;
  color: var(--on-surface-variant, #c7c4d7);
}

.icon-action-btn.active:disabled:hover {
  background: var(--surface-container-high, #23293c);
  color: var(--primary, #c0c1ff);
}

.icon-action-btn.scanning svg {
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to { transform: rotate(360deg); }
}

@media (prefers-reduced-motion: reduce) {
  .icon-action-btn.scanning svg {
    animation: none;
  }
}

.active-dot {
  position: absolute;
  top: 4px;
  right: 4px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--primary, #c0c1ff);
  box-shadow: 0 0 6px var(--primary, #c0c1ff);
}

.filter-popover {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  width: 190px;
  background: var(--surface-container-high, #23293c);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.5), 0 0 1px rgba(255, 255, 255, 0.1);
  padding: 8px 0;
  z-index: 100;
  display: flex;
  flex-direction: column;
}

.popover-section {
  display: flex;
  flex-direction: column;
}

.popover-label {
  padding: 4px 12px;
  font-size: 9px;
  font-weight: 700;
  color: var(--outline, #908fa0);
  text-transform: uppercase;
  letter-spacing: 0.06em;
}

.popover-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 12px;
  background: transparent;
  border: none;
  color: var(--on-surface, #dce1fb);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  transition: all 0.1s ease;
}

.popover-item:hover {
  background: var(--surface-container-highest, #2e3447);
  color: #ffffff;
}

.popover-item.active {
  color: var(--primary, #c0c1ff);
  font-weight: 600;
  background: rgba(192, 193, 255, 0.08);
}

.popover-count {
  font-size: 10px;
  color: var(--outline, #908fa0);
}

.check-icon {
  color: var(--primary, #c0c1ff);
}

.popover-divider {
  height: 1px;
  background: var(--outline-variant, #2e3447);
  margin: 6px 0;
}

.dropdown-fade-enter-active,
.dropdown-fade-leave-active {
  transition: all 0.15s cubic-bezier(0.16, 1, 0.3, 1);
}

.dropdown-fade-enter-from,
.dropdown-fade-leave-to {
  opacity: 0;
  transform: translateY(-4px) scale(0.97);
}

.catalog-list {
  flex: 1;
  overflow-y: auto;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.catalog-empty {
  padding: 3rem 1rem;
  text-align: center;
  color: var(--outline, #908fa0);
  font-size: 13px;
}

@media (max-width: 768px) {
  .icon-action-btn { width: 44px; height: 44px; }
  .popover-item { min-height: 44px; }
}
</style>
