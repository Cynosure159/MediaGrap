<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import * as api from '@/api/library'
import type { ArtworkCandidate, SidecarAsset } from '@/api/types'
import { logoArtworkKind } from './logoArtwork'
import ArtworkSelectionDialog from '../ArtworkSelectionDialog.vue'
import ArtworkPreview from '../ArtworkPreview.vue'
import { useArtwork } from '@/composables/useArtwork'

const props = defineProps<{
  itemId: number
  sidecars: SidecarAsset[]
  posterUrl: string
  backdropUrl: string
  csrfToken: string
  writable: boolean
  labels: Record<string, string>
}>()
const emit = defineEmits<{ applied: [] }>()

interface ResolvedAsset extends SidecarAsset {
  url: string
  filename: string
}

const localArtwork = computed<ResolvedAsset[]>(() =>
  props.sidecars
    .filter(asset => asset.kind === 'image')
    .map(asset => {
      const filename = asset.relativePath.split('/').pop() || ''
      return {
        ...asset,
        filename,
        url: api.mediaArtworkUrl(props.itemId, asset.relativePath),
      }
    })
)

const artworkKinds: ArtworkCandidate['kind'][] = ['poster', 'fanart', 'clearlogo', 'clearart', 'discart', 'banner', 'landscape']
const artworkKeywords: Record<Exclude<ArtworkCandidate['kind'], 'clearlogo'>, string[]> = {
  poster: ['poster', 'cover', 'folder'],
  fanart: ['fanart', 'backdrop', 'background'],
  clearart: ['clearart'],
  discart: ['discart', 'disc'],
  banner: ['banner'],
  landscape: ['landscape', 'keyart'],
}

function artworkNameMatches(filename: string, keywords: string[]) {
  const name = filename.replace(/\.[^/.]+$/, '').toLowerCase()
  return keywords.some(keyword => name === keyword || name.includes(keyword))
}

const resolvedLogoUrl = computed(() => localArtwork.value.find(logoArtworkKind)?.url || '')

function hasExistingArtwork(kind: ArtworkCandidate['kind']) {
  if (kind === 'clearlogo') return Boolean(resolvedLogoUrl.value)
  return localArtwork.value.some(asset => artworkNameMatches(asset.filename, artworkKeywords[kind]))
}

const existingArtworkKinds = computed<Partial<Record<ArtworkCandidate['kind'], boolean>>>(() =>
  Object.fromEntries(artworkKinds.map(kind => [kind, hasExistingArtwork(kind)]))
)

const { groups, selected, plan, error, isLoading, isApplying, load, scrape, select, preview, apply, retryIndex, closePlan } = useArtwork(
  () => props.itemId,
  () => props.csrfToken,
  kind => existingArtworkKinds.value[kind] === true,
)
const isCandidateDialogOpen = ref(false)
onMounted(() => load())
watch(() => props.itemId, () => {
  closePlan()
  void load()
})

async function openCandidateDialog() {
  if (!props.writable) return
  isCandidateDialogOpen.value = true
  await scrape()
}

async function previewSelectedArtwork() {
  if (!props.writable) return
  await preview()
  if (plan.value) isCandidateDialogOpen.value = false
}

async function handleApply() {
  if (!props.writable) return
  await apply()
	if (plan.value?.state === 'queued') {
    emit('applied')
  }
}

async function handleRetryIndex() {
  if (await retryIndex()) emit('applied')
}

function findArtworkUrl(keywords: string[]): string | undefined {
  const match = localArtwork.value.find(asset => artworkNameMatches(asset.filename, keywords))
  return match?.url
}

const resolvedPosterUrl = computed(() => {
  return findArtworkUrl(['poster', 'cover', 'folder']) || props.posterUrl || ''
})

const resolvedBackdropUrl = computed(() => {
  return findArtworkUrl(['fanart', 'backdrop', 'background', 'keyart']) || props.backdropUrl || ''
})

const resolvedBannerUrl = computed(() => {
  return findArtworkUrl(['banner']) || ''
})
</script>

<template>
  <section class="artwork-workshop-view">
    <!-- Top Action Bar -->
    <div class="workshop-header">
      <div class="header-left">
        <h2>{{ labels.artworkGallery || 'Artwork Gallery' }}</h2>
        <span class="sub-label">{{ labels.artworkDescription }}</span>
      </div>
      <div class="workshop-actions">
        <button class="btn btn-primary" type="button" :disabled="isLoading || !props.writable" @click="openCandidateDialog">
          <svg viewBox="0 0 24 24" fill="currentColor" width="14" height="14">
            <path d="M12 4V1L8 5l4 4V6c3.31 0 6 2.69 6 6 0 1.01-.25 1.97-.7 2.8l1.46 1.46C19.54 15.03 20 13.57 20 12c0-4.42-3.58-8-8-8zm0 14c-3.31 0-6-2.69-6-6 0-1.01.25-1.97.7-2.8L5.24 7.74C4.46 8.97 4 10.43 4 12c0 4.42 3.58 8 8 8v3l4-4-4-4v3z"/>
          </svg>
          {{ labels.scrapeFanart || 'Scrape All Artwork' }}
        </button>
      </div>
    </div>

    <div v-if="error && !isCandidateDialogOpen && !plan" class="artwork-error" role="alert">{{ error }}</div>
    <div class="artwork-entry-card">
      <div>
        <strong>{{ labels.artworkCandidates }}</strong>
        <span>{{ groups.length ? `${groups.length} ${labels.artworkGroups || 'groups'} · ${Object.values(selected).filter(Boolean).length} ${labels.artworkSelected}` : (labels.artworkNoCandidates || 'No artwork candidates loaded.') }}</span>
      </div>
      <button class="btn btn-outline" type="button" :disabled="isLoading || !props.writable" @click="openCandidateDialog">
        {{ labels.artworkRefresh || labels.scrapeFanart || 'Open artwork picker' }}
      </button>
    </div>

    <!-- Artwork Bento Grid -->
    <div class="artwork-layout-grid">
      <!-- Left Column: Primary Art (Poster & Logo) -->
      <div class="art-col-primary">
        <!-- Poster Section -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V5h14v14zm-5.04-6.71l-2.75 3.54-1.96-2.36L6.5 17h11l-3.54-4.71z"/>
              </svg>
              <span>{{ labels.poster || 'Poster' }}</span>
            </div>
            <span class="ratio-pill font-code">2:3</span>
          </div>

          <div class="poster-preview-box group">
            <img v-if="resolvedPosterUrl" :src="resolvedPosterUrl" :alt="labels.poster || 'Poster'" class="preview-img" />
            <div v-else class="preview-empty">
              <svg viewBox="0 0 24 24" fill="currentColor" width="40" height="40" opacity="0.3">
                <path d="M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4h-4z"/>
              </svg>
              <span>{{ labels.noPosterLoaded || 'No Poster' }}</span>
            </div>
          </div>
        </div>

        <!-- Clear Logo Section -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
              </svg>
              <span>{{ labels.clearLogo || 'Clear Logo' }}</span>
            </div>
          </div>

          <div class="logo-preview-box">
            <img v-if="resolvedLogoUrl" :src="resolvedLogoUrl" :alt="labels.logo || 'Logo'" class="logo-img-preview" />
            <div v-else class="preview-empty">
              <svg viewBox="0 0 24 24" fill="currentColor" width="36" height="36" opacity="0.3">
                <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
              </svg>
              <span>{{ labels.noLogoLoaded || 'No Clear Logo' }}</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Right Column: Wide Art (Backdrop & Banner) -->
      <div class="art-col-wide">
        <!-- Backdrop / Fanart Section -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z"/>
              </svg>
              <span>{{ labels.fanart || 'Fanart / Backdrop' }}</span>
            </div>
            <span class="ratio-pill font-code">16:9</span>
          </div>

          <div class="fanart-preview-box">
            <img v-if="resolvedBackdropUrl" :src="resolvedBackdropUrl" :alt="labels.fanart || 'Fanart'" class="preview-img" />
            <div v-else class="preview-empty">
              <svg viewBox="0 0 24 24" fill="currentColor" width="40" height="40" opacity="0.3">
                <path d="M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z"/>
              </svg>
              <span>{{ labels.fanartUnavailable || 'FANART MISSING' }}</span>
            </div>
          </div>
        </div>

        <!-- Banner Section -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V5h14v14z"/>
              </svg>
              <span>{{ labels.banner || 'Banner' }}</span>
            </div>
          </div>

          <div class="banner-preview-box">
            <img v-if="resolvedBannerUrl" :src="resolvedBannerUrl" :alt="labels.banner || 'Banner'" class="banner-img-preview" />
            <div v-else class="banner-sample-txt font-code">{{ labels.noBanner || 'No Banner Found' }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- Local Artwork Gallery (All 9+ files categorized) -->
    <section class="local-artwork-card">
      <div class="art-card-header">
        <div class="header-title"><span>{{ labels.localArtwork || 'Local artwork' }}</span></div>
        <span class="ratio-pill font-code">{{ localArtwork.length }} {{ labels.files }}</span>
      </div>
      <p v-if="localArtwork.length === 0" class="artwork-empty">{{ labels.noLocalArtwork || 'No local artwork found.' }}</p>
      <div v-else class="local-artwork-grid">
        <figure v-for="asset in localArtwork" :key="asset.relativePath" class="local-artwork-item">
          <img :src="asset.url" :alt="asset.relativePath" class="local-artwork-image" loading="lazy">
          <figcaption class="font-code">{{ asset.filename }}</figcaption>
        </figure>
      </div>
    </section>
    <ArtworkPreview
      v-if="plan"
      :plan="plan"
      :applying="isApplying || !writable"
      :error="error"
      :labels="labels"
      @apply="handleApply"
      @retry-index="handleRetryIndex"
      @close="closePlan"
    />
    <ArtworkSelectionDialog
      v-if="isCandidateDialogOpen"
      :groups="groups"
      :selected="selected"
      :labels="labels"
      :loading="isLoading"
      :writable="writable"
      :error="error"
      :existing-kinds="existingArtworkKinds"
	  :preview-url="candidate => api.artworkPreviewUrl(props.itemId, candidate.id)"
      @close="isCandidateDialogOpen = false"
      @scrape="scrape"
      @select="select"
      @preview="previewSelectedArtwork"
    />
  </section>
</template>

<style scoped src="./artworkWorkshop.css"></style>

<style scoped>
.artwork-error { padding: 8px 10px; border: 1px solid var(--error, #ffb4ab); border-radius: 5px; background: color-mix(in srgb, var(--error, #ffb4ab) 12%, transparent); color: var(--error, #ffb4ab); font-size: 12px; }
.artwork-entry-card { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 12px 14px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-lg, .5rem); background: var(--surface-container, #191f31); }
.artwork-entry-card > div { display: grid; gap: 4px; min-width: 0; }
.artwork-entry-card strong { color: var(--on-surface, #dce1fb); font-size: 13px; }
.artwork-entry-card span { overflow: hidden; color: var(--on-surface-variant, #c7c4d7); font-size: 11px; text-overflow: ellipsis; white-space: nowrap; }

@container (max-width: 520px) {
  .artwork-entry-card { align-items: stretch; flex-direction: column; }
}

.workshop-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.local-artwork-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(130px, 1fr));
  gap: 10px;
  margin-top: 10px;
}

.local-artwork-item {
  margin: 0;
  overflow: hidden;
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: 4px;
  background: var(--surface-container-low, #151b2d);
}

.local-artwork-image {
  display: block;
  width: 100%;
  aspect-ratio: 1.4;
  object-fit: cover;
  background: var(--surface-container-lowest, #070d1f);
}

.local-artwork-item figcaption {
  overflow: hidden;
  padding: 6px;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 10px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.artwork-empty {
  margin: 10px 0 0;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 12px;
}

</style>
