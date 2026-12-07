<script setup lang="ts">
import { computed, ref, watch } from 'vue'

const props = defineProps<{ poster: string; backdrop: string }>()
const failed = ref<string[]>([])
watch(() => [props.poster, props.backdrop], () => { failed.value = [] })
const sources = computed(() => [props.backdrop, props.poster].filter(url => url && !failed.value.includes(url)))

function onError(event: Event) {
  const image = event.currentTarget as HTMLImageElement
  const url = image.currentSrc === image.src ? sources.value[0] : sources.value.at(-1)
  if (url) failed.value.push(url)
}
</script>

<template>
  <header class="inspector-hero" :class="{ illustrated: sources.length }">
    <picture v-if="sources.length">
      <source media="(max-width: 760px)" :srcset="sources.at(-1)" />
      <img :src="sources[0]" alt="" @error="onError" />
    </picture>
    <slot />
  </header>
</template>

<style scoped>
.inspector-hero {
  position: relative;
  isolation: isolate;
  overflow: hidden;
  display: grid;
  align-items: end;
  min-width: 0;
  padding: clamp(16px, 2.6vw, 38px);
  background: linear-gradient(115deg, var(--surface-container-high), var(--surface-base));
  border-radius: var(--radius-lg);
}
.illustrated { min-height: clamp(230px, 33vh, 425px); }
picture, img, picture::after { position: absolute; inset: 0; width: 100%; height: 100%; }
picture { z-index: -1; }
img { object-fit: cover; object-position: center 36%; }
picture::after {
  content: '';
  background: linear-gradient(0deg, var(--surface-base), transparent 68%),
    linear-gradient(90deg, color-mix(in srgb, var(--surface-base) 92%, transparent), transparent 92%);
}
@media (max-width: 760px) {
  .illustrated { min-height: min(112vw, 52dvh); }
  picture::after { background: linear-gradient(0deg, var(--surface-base) 2%, color-mix(in srgb, var(--surface-base) 92%, transparent) 22%, transparent 75%); }
}
</style>
