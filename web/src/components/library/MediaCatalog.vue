<script setup lang="ts">
import { computed, shallowRef, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import type { Job, MediaItem, CatalogOptions } from '@/api/library'
import { useDismissiblePopover } from '@/composables/useDismissiblePopover'
import { directWriteLabel } from '@/composables/autoScrapeMatch'
import { useCatalogSort, movieSorts } from '@/composables/catalogSort'
import SearchBar from '@/components/common/SearchBar.vue'
import CatalogContextMenu, { type ContextMenuItem } from './CatalogContextMenu.vue'
import CatalogActiveJobBanner from './CatalogActiveJobBanner.vue'

const props = defineProps<{
  items: MediaItem[]
  total?: number | null
  loading?: boolean
  hasMore?: boolean
  loadError?: string | null
  selectedId: number | null
  activeJob: Job | undefined
  scanning?: boolean
  queuedCount?: number
  activeJobCount?: number
  labels: Record<string, string>
  initialQuery?: string
  initialOptions?: CatalogOptions
}>()

const emit = defineEmits<{
  search: [query: string, options: CatalogOptions]
  loadMore: []
  select: [id: number]
  openTab: [id: number, tab: 'overview' | 'artwork' | 'files']
  scrape: [item: MediaItem]
  autoScrape: [item: MediaItem]
  delete: [id: number]
  copyPath: [path: string]
  scan: []
}>()

const query = shallowRef('')
type FilterType = 'all' | 'unscraped' | 'nfo_missing' | 'poster_missing' | 'poster_candidates' | '4k' | '1080p'
const quickFilters = [
  { value: 'all', label: 'filterAll' },
  { value: 'poster_missing', label: 'posterMissing' },
  { value: 'nfo_missing', label: 'nfoMissing' },
  { value: 'poster_candidates', label: 'posterCandidates' },
] as const
const filterMode = shallowRef<FilterType>('all')
const sortLabels = { title: 'sortTitle', year: 'sortYear', size: 'sortSize', addedNewest: 'sortAddedNewest', addedOldest: 'sortAddedOldest' }
const sortMode = useCatalogSort('movies', movieSorts)
const { open: showFilterMenu, container: filterDropdownRef } = useDismissiblePopover()

function isFilterType(value: string | undefined): value is FilterType {
  return value === 'all' || value === 'unscraped' || value === 'nfo_missing' || value === 'poster_missing' || value === 'poster_candidates' || value === '4k' || value === '1080p'
}

if (props.initialQuery !== undefined) query.value = props.initialQuery
if (isFilterType(props.initialOptions?.filter)) filterMode.value = props.initialOptions.filter
if (props.initialOptions?.sort && movieSorts.includes(props.initialOptions.sort as typeof movieSorts[number])) {
  sortMode.value = props.initialOptions.sort as typeof movieSorts[number]
}

watch(() => props.initialQuery, value => {
  const next = value ?? ''
  if (next !== query.value) query.value = next
})
watch(() => props.initialOptions, value => {
  const nextFilter = isFilterType(value?.filter) ? value.filter : 'all'
  if (nextFilter !== filterMode.value) filterMode.value = nextFilter
  if (value?.sort && movieSorts.includes(value.sort as typeof movieSorts[number]) && value.sort !== sortMode.value) sortMode.value = value.sort as typeof movieSorts[number]
}, { deep: true })

const isFilterActive = computed(() => filterMode.value !== 'all' || sortMode.value !== 'title')

function submitSearch() {
  emit('search', query.value, { filter: filterMode.value, sort: sortMode.value })
}

function hasSidecar(item: MediaItem, kind: 'nfo' | 'fanart'): boolean {
  return item.sidecars.some(s => {
    if (s.valid === false) return false
    return s.kind === kind || (kind === 'fanart' && s.relativePath.toLowerCase().includes(kind))
  })
}

function hasLocalPoster(item: MediaItem): boolean {
  return item.localPoster === true
}

function getDirectoryPath(relativePath: string): string {
  const slashIndex = relativePath.lastIndexOf('/')
  return slashIndex > 0 ? relativePath.slice(0, slashIndex) : relativePath
}

// Keep DOM/image work bounded even after thousands of items have been fetched.
const listElement = shallowRef<HTMLElement | null>(null)
const scrollTop = shallowRef(0)
const viewportHeight = shallowRef(600)
const stride = 60 // 56px row + 4px spacing, per the catalog design tokens
const start = computed(() => Math.max(0, Math.floor(scrollTop.value / stride) - 5))
const end = computed(() => Math.min(props.items.length, Math.ceil((scrollTop.value + viewportHeight.value) / stride) + 5))
const visibleItems = computed(() => props.items.slice(start.value, end.value))
const count = computed(() => props.total === undefined ? props.items.length : props.total)
let resizeObserver: ResizeObserver | undefined

function checkMore() {
  const el = listElement.value
  if (!el || el.clientHeight <= 0) return
  if (!props.hasMore || props.loading || props.loadError) return

  const remainingScroll = el.scrollHeight - el.scrollTop - el.clientHeight
  if (remainingScroll < 300) {
    emit('loadMore')
  }
}

function onScroll() {
  scrollTop.value = listElement.value?.scrollTop || 0
  checkMore()
}

function onListKeydown(event: KeyboardEvent) {
  const target = event.target
  if (!(target instanceof HTMLElement)) return
  const row = target.closest<HTMLElement>('.media-row')
  if (!row || !listElement.value?.contains(row)) return
  if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp' && event.key !== 'Home' && event.key !== 'End') return
  const index = props.items.findIndex(item => item.id === Number(row.dataset.mediaId))
  if (index < 0) return
  let nextIndex = index
  if (event.key === 'ArrowDown') nextIndex = Math.min(props.items.length - 1, index + 1)
  if (event.key === 'ArrowUp') nextIndex = Math.max(0, index - 1)
  if (event.key === 'Home') nextIndex = 0
  if (event.key === 'End') nextIndex = props.items.length - 1
  if (nextIndex === index) return
  event.preventDefault()
  const next = props.items[nextIndex]
  if (!next) return
  emit('select', next.id)
  nextTick(() => {
    const nextElement = listElement.value?.querySelector<HTMLElement>(`[data-media-id="${next.id}"]`)
    nextElement?.focus()
  })
}

function resetScroll() {
  if (listElement.value) {
    listElement.value.scrollTop = 0
  }
  scrollTop.value = 0
}

let lastScrolledId: number | null = null

watch([filterMode, sortMode], () => {
  lastScrolledId = null
  resetScroll()
  submitSearch()
})

watch(() => props.items, async (items) => {
  if (!items.length) {
    lastScrolledId = null
    resetScroll()
  } else if (props.selectedId !== null && props.selectedId !== lastScrolledId) {
    scrollToActiveItem()
  }
  await nextTick()
  checkMore()
})

function scrollToActiveItem() {
  if (props.selectedId === null || !listElement.value) return
  const index = props.items.findIndex(item => item.id === props.selectedId)
  if (index === -1) return
  lastScrolledId = props.selectedId
  const el = listElement.value
  const targetTop = index * stride
  // If the target item is outside the visible viewport, scroll it into view
  if (targetTop < el.scrollTop || targetTop + stride > el.scrollTop + el.clientHeight) {
    const desired = Math.max(0, targetTop - Math.floor(el.clientHeight / 2) + Math.floor(stride / 2))
    el.scrollTop = desired
    scrollTop.value = desired
  }
}

watch(() => props.selectedId, (id) => {
  if (id === null) {
    lastScrolledId = null
    return
  }
  nextTick(() => scrollToActiveItem())
})

watch(() => props.loading, async () => {
  await nextTick()
  checkMore()
})

onMounted(() => {
  if (props.selectedId !== null) {
    scrollToActiveItem()
  }
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      viewportHeight.value = listElement.value?.clientHeight || 600
      checkMore()
    })
    if (listElement.value) {
      resizeObserver.observe(listElement.value)
    }
  }
})

onBeforeUnmount(() => resizeObserver?.disconnect())

function setFilter(f: FilterType) {
  filterMode.value = f
  showFilterMenu.value = false
}

function setSort(s: typeof movieSorts[number]) {
  sortMode.value = s
  showFilterMenu.value = false
}

const contextMenu = shallowRef<{ x: number; y: number; item: MediaItem } | null>(null)
const contextMenuItems = computed<ContextMenuItem[]>(() => {
  if (!contextMenu.value) return []
  return [
    { id: 'autoScrape', label: props.labels.contextAutoScrape || 'Auto-scrape', hint: directWriteLabel(props.labels) },
    { id: 'scrape', label: props.labels.contextScrape || 'Scrape' },
    { id: 'overview', label: props.labels.contextOpenOverview || 'Open overview', dividerBefore: true },
    { id: 'artwork', label: props.labels.contextOpenArtwork || 'Artwork' },
    { id: 'files', label: props.labels.contextOpenFiles || 'File audit & rename' },
    { id: 'copyPath', label: props.labels.contextCopyPath || 'Copy relative path' },
    {
      id: 'delete',
      label: props.labels.contextRemoveIndex || 'Remove from library',
      danger: true,
      dividerBefore: true,
      confirmLabel: props.labels.contextRemoveConfirm || 'Confirm remove (DB only)',
      confirmHint: props.labels.contextRemoveHint || 'Removes only the database index; disk files stay untouched.',
    },
  ]
})

function openContextMenu(event: MouseEvent, item: MediaItem) {
  contextMenu.value = { x: event.clientX, y: event.clientY, item }
}

function openRowMenu(event: MouseEvent, item: MediaItem) {
  const element = event.currentTarget as HTMLElement | null
  const rect = element?.getBoundingClientRect()
  contextMenu.value = {
    x: rect?.right ?? event.clientX,
    y: rect?.bottom ?? event.clientY,
    item,
  }
}

function handleContextAction(actionId: string) {
  const item = contextMenu.value?.item
  if (!item) return
  if (actionId === 'scrape') {
    emit('scrape', item)
  } else if (actionId === 'autoScrape') {
    emit('autoScrape', item)
  } else if (actionId === 'overview' || actionId === 'artwork' || actionId === 'files') {
    emit('openTab', item.id, actionId)
  } else if (actionId === 'copyPath') {
    emit('copyPath', item.relativePath)
  } else if (actionId === 'delete') {
    emit('delete', item.id)
  }
}
</script>

<template>
  <aside class="catalog-panel" :aria-label="labels.movieList || 'Movie List'">
    <!-- Header with Search and Stats -->
    <div class="catalog-header">
      <!-- Search Input -->
      <SearchBar
        v-model="query"
        :placeholder="labels.search || 'Search movies…'"
        @search="submitSearch"
      />

      <div class="catalog-quick-filters">
        <button v-for="filter in quickFilters" :key="filter.value" type="button"
          :aria-pressed="filterMode === filter.value" @click="setFilter(filter.value)">
          {{ labels[filter.label] || filter.label }}
        </button>
      </div>

      <!-- Count & Actions Bar -->
      <div class="catalog-toolbar">
        <div class="catalog-stats">
          <span class="count-main">{{ count ?? '—' }} {{ labels.movies || '电影' }}</span>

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
                    @click="setFilter('all')"
                  >
                    <span>{{ labels.filterAll || 'All' }}</span>
                  </button>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === 'unscraped' }"
                    @click="setFilter('unscraped')"
                  >
                    <span>{{ labels.filterUnscraped || 'Unscraped' }}</span>

                  </button>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === 'poster_candidates' }"
                    @click="setFilter('poster_candidates')"
                  >
                    <span>{{ labels.posterCandidates || 'Remote poster candidates' }}</span>
                  </button>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === '4k' }"
                    @click="setFilter('4k')"
                  >
                    <span>{{ labels.filter4K || '4K UHD' }}</span>
                  </button>
                  <button
                    type="button"
                    class="popover-item"
                    :class="{ active: filterMode === '1080p' }"
                    @click="setFilter('1080p')"
                  >
                    <span>{{ labels.filter1080p || '1080p FHD' }}</span>
                  </button>
                </div>

                <div class="popover-divider"></div>

                <div class="popover-section">
                  <span class="popover-label">{{ labels.sortMovies || 'Sort by' }}</span>
                  <button v-for="choice in movieSorts" :key="choice" type="button" class="popover-item"
                    :class="{ active: sortMode === choice }" :aria-pressed="sortMode === choice" @click="setSort(choice)">
                    <span>{{ labels[sortLabels[choice]] }}</span>
                    <svg v-if="sortMode === choice" class="check-icon" viewBox="0 0 24 24" fill="currentColor" width="12" height="12">
                      <path d="M9 16.17L4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z"/>
                    </svg>
                  </button>
                </div>
              </div>
            </Transition>
          </div>

          <!-- Scan Button -->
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

    <!-- Movie Items List -->
    <div ref="listElement" class="catalog-list" :aria-busy="loading" @scroll.passive="onScroll" @keydown="onListKeydown">
      <div :style="{ height: `${start * stride}px` }" aria-hidden="true"></div>
      <div
        v-for="item in visibleItems"
        :key="item.id"
        class="media-row group"
        :data-media-id="item.id"
        :class="{ 'media-row--active': selectedId === item.id }"
        role="button"
        tabindex="0"
        :aria-selected="selectedId === item.id"
        :aria-label="item.title || item.titleHint"
        @keydown.enter="emit('select', item.id)"
        @keydown.space.prevent="emit('select', item.id)"
        @click="emit('select', item.id)"
        @contextmenu.prevent="openContextMenu($event, item)"
      >
        <div class="thumb-box">
          <img
            v-if="item.posterUrl"
            :src="item.posterUrl"
            :alt="item.title || item.titleHint"
            class="thumb-img"
            loading="lazy"
            decoding="async"
          />
          <div v-else class="thumb-placeholder">
            <svg viewBox="0 0 24 24" fill="currentColor" width="18" height="18" opacity="0.35">
              <path d="M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4h-4z"/>
            </svg>
          </div>
        </div>

        <!-- Movie Info -->
        <div class="row-info">
          <div class="title-primary" :title="item.title || item.titleHint">
            {{ item.title || item.titleHint }}
          </div>
          <div v-if="getDirectoryPath(item.relativePath) !== (item.title || item.titleHint)" class="title-sub" :title="item.relativePath">
            {{ getDirectoryPath(item.relativePath) }}
          </div>
          <div class="row-meta">
            <span class="year-txt font-code">{{ item.year ?? item.yearHint ?? '—' }}</span>
            <span v-if="!hasLocalPoster(item)" class="missing-poster">{{ labels.posterMissing }}</span>
            <div class="status-dots">
              <!-- NFO Status Dot -->
              <span
                class="dot"
                :class="hasSidecar(item, 'nfo') ? 'dot-ok' : 'dot-warn'"
                :title="hasSidecar(item, 'nfo') ? (labels.nfoReady || 'NFO Complete') : (labels.nfoMissing || 'NFO Missing')"
              ></span>
              <!-- Poster Status Dot -->
              <span
                class="dot"
                :class="hasLocalPoster(item) ? 'dot-ok' : 'dot-warn'"
                :title="hasLocalPoster(item) ? (labels.posterReady || 'Poster Complete') : (labels.posterMissing || 'Poster Missing')"
              ></span>
              <!-- Fanart Status Dot -->
              <span
                class="dot"
                :class="hasSidecar(item, 'fanart') ? 'dot-ok' : 'dot-off'"
                :title="hasSidecar(item, 'fanart') ? (labels.fanartReady || 'Fanart Complete') : (labels.fanartMissing || 'Fanart Missing')"
              ></span>
            </div>
          </div>
        </div>

        <button
          type="button"
          class="row-more-button"
          :aria-label="labels.contextMore || 'More actions'"
          :title="labels.contextMore || 'More actions'"
          @click.stop="openRowMenu($event, item)"
        >
          <span aria-hidden="true">⋯</span>
        </button>
      </div>

      <div :style="{ height: `${Math.max(0, items.length - end) * stride}px` }" aria-hidden="true"></div>
      <div class="load-status" role="status">
        <template v-if="loading">{{ labels.loading }}</template>
        <button v-else-if="loadError" type="button" class="btn-secondary" @click="emit('loadMore')">{{ labels.catalogRetry || 'Retry loading' }}</button>
        <template v-else-if="count !== null">{{ labels.catalogLoaded || 'Loaded' }} {{ items.length }} / {{ count }}</template>
      </div>
      <!-- Empty State -->
      <div v-if="items.length === 0 && !loading && !loadError" class="catalog-empty">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" width="32" height="32" class="empty-icon">
          <rect x="2" y="4" width="20" height="16" rx="2" />
          <path d="M8 4v16M16 4v16M2 12h20" />
        </svg>
        <p>{{ labels.noFilms || 'No media items found.' }}</p>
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

.count-unscraped {
  font-size: 11px;
  color: var(--tertiary, #ffb95f);
  font-family: var(--font-data);
}

.toolbar-actions {
  display: flex;
  gap: 4px;
}

.filter-dropdown-wrap {
  position: relative;
}

.icon-action-btn {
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

.filter-popover {
  position: absolute;
  top: calc(100% + 6px);
  right: 0;
  width: 180px;
  background: var(--surface-container-high, #23293c);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.375rem);
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.5);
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
  transition: background 0.1s ease;
}

.popover-item:hover {
  background: var(--surface-container-highest, #2e3447);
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

.popover-divider {
  height: 1px;
  background: var(--outline-variant, #2e3447);
  margin: 6px 0;
}

.catalog-list {
  flex: 1;
  overflow-y: auto;
  padding: 6px;
  min-height: 0;
  overflow-anchor: none;
}

.load-status { padding: 12px; text-align: center; font-size: 11px; color: var(--on-surface-variant); }

.media-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 4px 8px;
  box-sizing: border-box;
  height: 56px;
  margin-bottom: 4px;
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

.thumb-box {
  position: relative;
  width: 32px;
  height: 48px;
  border-radius: var(--radius-sm, 0.25rem);
  overflow: hidden;
  background: var(--surface-container-high);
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

.row-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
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

@media (max-width: 768px) {
  .icon-action-btn { width: 44px; height: 44px; }
  .search-input { height: 44px; }
  .row-more-button { display: flex; }
}

.title-sub {
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
  opacity: 0.7;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  line-height: 1.2;
}

.row-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 1px;
}

.year-txt {
  font-size: 11px;
  color: var(--on-surface-variant, #c7c4d7);
}

.status-dots {
  display: flex;
  align-items: center;
  gap: 4px;
}

.catalog-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 3rem 1rem;
  text-align: center;
  color: var(--outline, #908fa0);
  font-size: 13px;
}

.empty-icon {
  opacity: 0.4;
}

 .catalog-quick-filters { display: flex; flex-wrap: wrap; gap: 4px; }
.catalog-quick-filters button { background: transparent; border: 0; padding: 5px 8px; border-radius: var(--radius-sm); color: var(--on-surface-variant); cursor: pointer; }
.catalog-quick-filters button[aria-pressed="true"] { color: var(--primary); background: color-mix(in srgb, var(--primary) 14%, transparent); }
.missing-poster { font-size: 11px; color: var(--tertiary); }
</style>
