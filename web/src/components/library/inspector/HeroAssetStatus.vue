<script setup lang="ts">
defineProps<{ items: { label: string; ok: boolean }[]; labels: Record<string, string> }>()
</script>

<template>
  <ul class="hero-health-strip" :aria-label="labels.assetStatus">
    <li v-for="item in items" :key="item.label" class="hero-health-item">
      <i class="dot" :class="item.ok ? 'dot-ok' : 'dot-warn'" role="img" :aria-label="item.ok ? labels.assetPresent : labels.assetMissing"></i>
      {{ item.label }}
    </li>
  </ul>
</template>

<style scoped>
.hero-health-strip {
  margin: 0;
  padding: 0;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 12px;
  color: var(--on-surface-variant);
}

.hero-health-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

</style>
