<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'

export interface ContextMenuItem {
  id: string
  label: string
  hint?: string
  danger?: boolean
  dividerBefore?: boolean
  confirmLabel?: string
  confirmHint?: string
}

const props = defineProps<{
  open: boolean
  x: number
  y: number
  items: ContextMenuItem[]
}>()

const emit = defineEmits<{
  close: []
  action: [id: string]
}>()

const pendingConfirmId = ref<string | null>(null)
const menuRef = ref<HTMLElement | null>(null)

const positionStyle = computed(() => {
  const menuWidth = 220
  const menuHeight = Math.max(120, props.items.length * 36 + 32 + (props.items.some(item => item.hint) ? 32 : 0))
  const maxX = typeof window !== 'undefined' ? Math.max(8, window.innerWidth - menuWidth - 8) : props.x
  const maxY = typeof window !== 'undefined' ? Math.max(8, window.innerHeight - menuHeight - 8) : props.y
  return {
    left: `${Math.min(Math.max(8, props.x), maxX)}px`,
    top: `${Math.min(Math.max(8, props.y), maxY)}px`,
  }
})

function handleSelect(item: ContextMenuItem) {
  if (item.confirmLabel && pendingConfirmId.value !== item.id) {
    pendingConfirmId.value = item.id
    return
  }
  pendingConfirmId.value = null
  emit('action', item.id)
  emit('close')
}

function onPointerDown(event: MouseEvent) {
  if (menuRef.value && event.target instanceof Node && menuRef.value.contains(event.target)) return
  emit('close')
}

function onKeyDown(event: KeyboardEvent) {
  if (event.key === 'Escape') emit('close')
}

function onViewportChange() {
  emit('close')
}

function attachListeners() {
  window.addEventListener('mousedown', onPointerDown, true)
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('resize', onViewportChange)
  window.addEventListener('scroll', onViewportChange, true)
}

function detachListeners() {
  window.removeEventListener('mousedown', onPointerDown, true)
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('resize', onViewportChange)
  window.removeEventListener('scroll', onViewportChange, true)
}

watch(
  () => props.open,
  (isOpen) => {
    pendingConfirmId.value = null
    if (isOpen) attachListeners()
    else detachListeners()
  },
  { immediate: true },
)

onBeforeUnmount(detachListeners)
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      ref="menuRef"
      class="catalog-context-menu"
      role="menu"
      :style="positionStyle"
      @contextmenu.prevent
    >
      <template v-for="item in items" :key="item.id">
        <div v-if="item.dividerBefore" class="context-divider" role="separator"></div>
        <button
          type="button"
          class="context-item"
          :class="{
            'context-item--danger': item.danger,
            'context-item--confirm': pendingConfirmId === item.id,
          }"
          role="menuitem"
          @click="handleSelect(item)"
        >
          <span>{{ pendingConfirmId === item.id ? item.confirmLabel : item.label }}</span>
          <small v-if="item.hint" class="context-hint">{{ item.hint }}</small>
        </button>
        <p v-if="pendingConfirmId === item.id && item.confirmHint" class="context-confirm-hint">
          {{ item.confirmHint }}
        </p>
      </template>
    </div>
  </Teleport>
</template>

<style scoped>
.catalog-context-menu {
  position: fixed;
  z-index: 1000;
  width: 220px;
  padding: 5px;
  background: var(--surface-container-high, #23293c);
  border: 1px solid var(--outline-variant, #2e3447);
  border-radius: var(--radius-md, 0.5rem);
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.45);
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.context-divider {
  height: 1px;
  background: var(--outline-variant, #2e3447);
  margin: 4px 2px;
}

.context-item {
  width: 100%;
  min-height: 44px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: space-between;
  padding: 7px 10px;
  border: none;
  border-radius: var(--radius-sm, 0.25rem);
  background: transparent;
  color: var(--on-surface, #dce1fb);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  transition: background 0.12s ease, color 0.12s ease;
}

.context-hint {
  margin-top: 3px;
  color: var(--warning);
  font-size: 11px;
  line-height: 1.35;
}

.context-item:hover {
  background: var(--surface-container-highest, #2e3447);
}

.context-item--danger {
  color: var(--error, #ffb4ab);
}

.context-item--danger:hover {
  background: rgba(244, 63, 94, 0.16);
}

.context-item--confirm {
  background: rgba(244, 63, 94, 0.22);
  font-weight: 600;
}

.context-confirm-hint {
  margin: 2px 6px 4px;
  font-size: 11px;
  line-height: 1.35;
  color: var(--on-surface-variant, #c7c4d7);
}
</style>
