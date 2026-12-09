<script setup lang="ts">
import type { TVArtwork, TVSelection } from '@/api/types'
import TVArtworkPanel from '../TVArtworkPanel.vue'
import TVArtworkPicker from './TVArtworkPicker.vue'

defineProps<{
  showId: number
  selection: TVSelection | null
  posterUrl?: string
  backdropUrl?: string
  logoUrl?: string
  bannerUrl?: string
  seasonPosterUrl?: string
  scopedArtwork: TVArtwork[]
  csrfToken: string
  writable: boolean
  labels: Record<string, string>
  episodeTitleText?: string
}>()
const emit = defineEmits<{ applied: [] }>()
</script>

<template>
  <section class="artwork-workshop-view">
    <div class="workshop-header">
      <div class="header-left">
        <h2>
          {{ selection?.kind === 'episode' ? (labels.episodeArtwork || '单集剧照与图片') : selection?.kind === 'season' ? (labels.seasonArtwork || '季海报与背景图') : (labels.artworkGallery || '剧集图片与背景图库') }}
        </h2>
        <span class="sub-label">
          {{ selection?.kind === 'episode' ? (episodeTitleText || labels.episodeArtwork) : selection?.kind === 'season' ? (labels.seasonFormat || 'Season {n}').replace('{n}', String(selection.seasonNumber)) : labels.artworkDescription }}
        </span>
      </div>
      <TVArtworkPicker :show-id="showId" :selection="selection" :scoped-artwork="scopedArtwork" :csrf-token="csrfToken" :writable="writable" :labels="labels" @applied="emit('applied')" />
    </div>

    <div class="artwork-layout-grid">
      <!-- Left Column: Primary Art (Poster & Logo / Season Art) -->
      <div class="art-col-primary">
        <!-- Poster / Episode Still Card -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V5h14v14zm-5.04-6.71l-2.75 3.54-1.96-2.36L6.5 17h11l-3.54-4.71z"/>
              </svg>
              <span>{{ selection?.kind === 'episode' ? (labels.episodeThumb || '单集剧照 / 缩略图') : selection?.kind === 'season' ? (labels.seasonPoster || '季海报 (Season Poster)') : (labels.poster || '剧集海报 (Poster)') }}</span>
            </div>
            <span class="ratio-pill font-code">{{ selection?.kind === 'episode' ? '16:9' : '2:3' }}</span>
          </div>
          <div :class="selection?.kind === 'episode' ? 'fanart-preview-box' : 'poster-preview-box'" class="group">
            <img v-if="posterUrl" :src="posterUrl" :alt="labels.poster || 'Poster'" class="preview-img" />
            <div v-else class="preview-empty">
              <svg viewBox="0 0 24 24" fill="currentColor" width="40" height="40" opacity="0.3">
                <path d="M21 3H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h5v2h8v-2h5c1.1 0 1.99-.9 1.99-2L23 5c0-1.1-.9-2-2-2zm0 14H3V5h18v12z"/>
              </svg>
              <span>{{ labels.noPosterLoaded || '暂无图片' }}</span>
            </div>
          </div>
        </div>

        <!-- Clear Logo / Season Poster Card -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19.35 10.04C18.67 6.59 15.64 4 12 4 9.11 4 6.6 5.64 5.35 8.04 2.34 8.36 0 10.91 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z"/>
              </svg>
              <span>{{ selection?.kind === 'episode' ? labels.seasonPoster : (labels.clearLogo || '透明标志 (Clear Logo)') }}</span>
            </div>
          </div>

          <!-- When episode is selected: show season poster -->
          <div v-if="selection?.kind === 'episode'" class="poster-preview-box">
            <img v-if="seasonPosterUrl" :src="seasonPosterUrl" :alt="labels.seasonPoster" class="preview-img" />
            <div v-else class="preview-empty"><span>{{ labels.noSeasonPoster }}</span></div>
          </div>
          <!-- When show or season is selected: show Clear Logo -->
          <div v-else class="logo-preview-box">
            <img v-if="logoUrl" :src="logoUrl" :alt="labels.logo || 'Logo'" class="logo-img-preview" />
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
        <!-- Backdrop / Fanart Card -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z"/>
              </svg>
              <span>{{ selection?.kind === 'season' ? labels.seasonBackdrop : (labels.fanart || '背景图 / Fanart') }}</span>
            </div>
            <span class="ratio-pill font-code">16:9</span>
          </div>
          <div class="fanart-preview-box">
            <img v-if="backdropUrl" :src="backdropUrl" :alt="labels.fanart || 'Fanart'" class="preview-img" />
            <div v-else class="preview-empty">
              <svg viewBox="0 0 24 24" fill="currentColor" width="40" height="40" opacity="0.3">
                <path d="M21 19V5c0-1.1-.9-2-2-2H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2zM8.5 13.5l2.5 3.01L14.5 12l4.5 6H5l3.5-4.5z"/>
              </svg>
              <span>{{ labels.fanartUnavailable || 'FANART MISSING' }}</span>
            </div>
          </div>
        </div>

        <!-- Banner Card -->
        <div class="art-card">
          <div class="art-card-header">
            <div class="header-title">
              <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
                <path d="M19 3H5c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h14c1.1 0 2-.9 2-2V5c0-1.1-.9-2-2-2zm0 16H5V5h14v14z"/>
              </svg>
              <span>{{ selection?.kind === 'season' ? labels.seasonBanner : (labels.banner || '横幅 (Banner)') }}</span>
            </div>
          </div>
          <div class="banner-preview-box">
            <img v-if="bannerUrl" :src="bannerUrl" :alt="labels.banner" class="banner-img-preview" />
            <div v-else class="banner-sample-txt font-code">{{ labels.noBanner || '暂无横幅' }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- Local Indexed Assets Card -->
    <section class="local-artwork-card">
      <div class="art-card-header">
        <div class="header-title">
          <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="title-icon">
            <path d="M4 6H2v14c0 1.1.9 2 2 2h14v-2H4V6zm16-4H8c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V4c0-1.1-.9-2-2-2zm0 14H8V4h12v12z"/>
          </svg>
          <span>{{ labels.localArtwork }}</span>
        </div>
        <span class="ratio-pill font-code">{{ scopedArtwork.length }} {{ labels.files }}</span>
      </div>
      <TVArtworkPanel :show-id="showId" :assets="scopedArtwork" :labels="labels" />
    </section>
  </section>
</template>

<style scoped src="./artworkWorkshop.css"></style>
