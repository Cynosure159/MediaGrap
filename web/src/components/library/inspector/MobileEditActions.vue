<script setup lang="ts">
defineProps<{ saveLabel: string; cancelLabel: string; writable: boolean; saving: boolean }>()
const emit = defineEmits<{ save: []; cancel: [] }>()
</script>

<template>
  <div class="mobile-save-bar">
    <button class="btn btn-primary" type="button" :disabled="!writable || saving" @click="emit('save')">{{ saveLabel }}</button>
    <button class="btn btn-outline" type="button" :disabled="saving" @click="emit('cancel')">{{ cancelLabel }}</button>
  </div>
</template>

<style scoped>
.mobile-save-bar { display: none; }
@media (max-width: 760px) {
  .mobile-save-bar {
    flex: none;
    display: flex;
    gap: 8px;
    padding: 8px 16px;
    background: var(--surface-container);
    border-top: 1px solid var(--outline-variant);
  }
  .mobile-save-bar button { min-height: 44px; }
}
</style>
