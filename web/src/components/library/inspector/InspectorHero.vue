<script setup lang="ts">
import { computed, ref, watch } from 'vue'

const props = defineProps<{ poster: string; backdrop: string }>()
const failed = ref<string[]>([])
watch(() => [props.poster, props.backdrop], () => { failed.value = [] })
const sources = computed(() => [props.backdrop, props.poster].filter(url => url && !failed.value.includes(url)))
const showPosterCard = computed(() => Boolean(props.poster && !failed.value.includes(props.poster)))

function onError(event: Event) {
  const image = event.currentTarget as HTMLImageElement
  const url = image.currentSrc === image.src ? sources.value[0] : sources.value.at(-1)
  if (url && !failed.value.includes(url)) failed.value.push(url)
}

function onPosterError() {
  if (props.poster && !failed.value.includes(props.poster)) failed.value.push(props.poster)
}
</script>

<template>
  <header class="inspector-hero" :class="{ illustrated: sources.length }">
    <picture v-if="sources.length" class="hero-backdrop-picture">
      <source media="(max-width: 760px)" :srcset="sources.at(-1)" />
      <img :src="sources[0]" alt="" @error="onError" />
    </picture>
    <slot name="top" />
    <div class="hero-content-row">
      <div v-if="showPosterCard" class="hero-poster-card">
        <img :src="poster" alt="" class="hero-poster-img" @error="onPosterError" />
      </div>
      <div class="hero-slot-main">
        <slot />
      </div>
      <div v-if="$slots.aside" class="hero-slot-aside">
        <slot name="aside" />
      </div>
    </div>
  </header>
</template>

<style scoped>
.inspector-hero {
  position: relative;
  isolation: isolate;
  overflow: hidden;
  display: flex;
  align-items: flex-end;
  min-width: 0;
  padding: clamp(20px, 2.4vw, 28px) clamp(16px, 2.4vw, 28px);
  background: var(--surface-container);
  border-radius: 0;
}
.illustrated {
  min-height: clamp(300px, 38vh, 380px);
}
.hero-backdrop-picture,
.hero-backdrop-picture img,
.hero-backdrop-picture::after {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
.hero-backdrop-picture {
  z-index: -1;
}
.hero-backdrop-picture img {
  object-fit: cover;
  object-position: center 35%;
}
.hero-backdrop-picture::after {
  content: '';
  background:
    linear-gradient(
      0deg,
      var(--surface-base) 0%,
      color-mix(in srgb, var(--surface-base) 58%, transparent) 46%,
      color-mix(in srgb, var(--surface-base) 12%, transparent) 100%
    ),
    linear-gradient(
      90deg,
      color-mix(in srgb, var(--surface-base) 82%, transparent) 0%,
      transparent 62%
    );
}

.hero-content-row {
  position: relative;
  z-index: 1;
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: flex-end;
  gap: 22px;
}

.hero-poster-card {
  width: 136px;
  aspect-ratio: 2 / 3;
  border-radius: var(--radius-md);
  overflow: hidden;
  flex-shrink: 0;
  background: var(--surface-container-high);
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.55);
  outline: 1px solid rgba(255, 255, 255, 0.1);
}

.hero-poster-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.hero-slot-main {
  flex: 1;
  min-width: 0;
}

.hero-slot-aside {
  margin-left: auto;
  flex-shrink: 0;
  align-self: flex-end;
}

@media (max-width: 960px) {
  .hero-content-row {
    flex-wrap: wrap;
    gap: 16px;
  }
  .hero-poster-card {
    width: 108px;
  }
  .hero-slot-aside {
    margin-left: 0;
    width: 100%;
  }
}

@media (max-width: 760px) {
  .illustrated {
    min-height: min(112vw, 52dvh);
  }
  .hero-poster-card {
    display: none;
  }
  .hero-backdrop-picture::after {
    background: linear-gradient(
      0deg,
      var(--surface-base) 2%,
      color-mix(in srgb, var(--surface-base) 65%, transparent) 36%,
      transparent 74%
    );
  }
}
@media (max-width: 760px) {
  .inspector-hero:not(.illustrated) { flex-direction: column; align-items: stretch; }
}
</style>
