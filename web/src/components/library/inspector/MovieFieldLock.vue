<script setup lang="ts">
const props = defineProps<{
  field: string
  fieldLabel: string
  lockedFields: string[]
  disabled: boolean
  labels: Record<string, string>
}>()
const emit = defineEmits<{ toggle: [field: string] }>()
</script>

<template>
  <button
    type="button"
    class="btn btn-outline field-lock"
    :data-lock-field="field"
    :aria-label="`${labels.movieFieldLock || 'Protect from provider replacement'}: ${fieldLabel}`"
    :aria-pressed="lockedFields.includes(field)"
    :disabled="disabled"
    @click="emit('toggle', props.field)"
  >
    <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" width="14" height="14">
      <rect x="5" y="10" width="14" height="11" rx="2" />
      <path v-if="lockedFields.includes(field)" d="M8 10V7a4 4 0 0 1 8 0v3" />
      <path v-else d="M8 10V7a4 4 0 0 1 8 0" />
    </svg>
    <span>{{ lockedFields.includes(field) ? (labels.locked || 'Locked') : (labels.lock || 'Lock') }}</span>
  </button>
</template>

<style scoped>
.field-lock {
  align-self: flex-start;
  flex-shrink: 0;
  font-size: 11px;
  gap: 4px;
  white-space: nowrap;
}
.field-lock:not(:disabled) {
  border-color: var(--outline-variant, #2e3447);
}
.field-lock[aria-pressed="true"] {
  color: var(--tertiary, #ffb95f);
  border-color: currentColor;
}
.field-lock:focus-visible {
  outline: 2px solid var(--primary, #c0c1ff);
  outline-offset: 2px;
}
@media (max-width: 768px) {
  .field-lock { min-height: 44px; }
}

.field-lock:disabled {
  padding: 2px;
  min-height: 0;
  height: auto;
  background: transparent;
  border-color: transparent;
}
.field-lock:disabled span { display: none; }
.field-lock:disabled[aria-pressed="false"] { display: none; }

</style>
