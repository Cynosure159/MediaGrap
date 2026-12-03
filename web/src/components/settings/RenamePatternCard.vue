<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { previewRenamePattern, type RenamePatternPreviewResult } from '@/api/library'

export interface RenameTokenMeta {
  token: string
  nameZh: string
  nameEn: string
  example: string
  category: 'id' | 'number' | 'spec' | 'other'
}

export interface RenamePresetOption {
  nameZh: string
  nameEn: string
  pattern: string
}

const props = defineProps<{
  kind: 'movie' | 'tv'
  inputId: string
  modelValue: string
  defaultPattern: string
  heading: string
  resetLabel: string
  previewTitle: string
  previewRoot: string
  presets: RenamePresetOption[]
  tokens: RenameTokenMeta[]
  sampleComplete: Record<string, string>
  sampleMissing: Record<string, string>
  insertionMode: 'required' | 'optional'
  insertionPrefix: string
  insertionSuffix: string
  sampleMode: 'complete' | 'missingOptional'
  csrfToken: string
  zh: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  'update:insertionMode': [value: 'required' | 'optional']
  'update:insertionPrefix': [value: string]
  'update:insertionSuffix': [value: string]
  'update:sampleMode': [value: 'complete' | 'missingOptional']
}>()

const inputRef = ref<HTMLInputElement | null>(null)
const isDefault = computed(() => props.modelValue === props.defaultPattern)
const preview = ref<RenamePatternPreviewResult | null>(null)
let previewGeneration = 0

function insertToken(tokenName: string) {
  const token = props.insertionMode === 'optional'
    ? '${' + props.insertionPrefix + ',' + tokenName + ',' + props.insertionSuffix + '}'
    : '${' + tokenName + '}'
  const input = inputRef.value
  if (!input) {
    emit('update:modelValue', props.modelValue + token)
    return
  }

  const start = input.selectionStart ?? input.value.length
  const end = input.selectionEnd ?? input.value.length
  const currentVal = input.value
  emit('update:modelValue', currentVal.substring(0, start) + token + currentVal.substring(end))

  setTimeout(() => {
    input.focus()
    const nextPos = start + token.length
    input.setSelectionRange(nextPos, nextPos)
  }, 0)
}

async function runPreview(pattern: string, mode: 'complete' | 'missingOptional', generation: number) {
  if (!pattern.trim()) {
    preview.value = { ok: false, error: props.zh ? '重命名规则不能为空' : 'Rename pattern is required' }
    return
  }
  try {
    const res = await previewRenamePattern(props.csrfToken, {
      kind: props.kind,
      pattern,
      values: mode === 'complete' ? props.sampleComplete : props.sampleMissing,
    })
    if (generation !== previewGeneration) return
    preview.value = res
  } catch (caught) {
    if (generation !== previewGeneration) return
    preview.value = {
      ok: false,
      error: caught instanceof Error ? caught.message : props.zh ? '预览失败' : 'Preview failed',
    }
  }
}

watch(
  () => [props.modelValue, props.sampleMode, props.csrfToken] as const,
  ([pattern, mode], previous, onCleanup) => {
    const generation = ++previewGeneration
    preview.value = null
    let timer: ReturnType<typeof setTimeout> | undefined
    onCleanup(() => {
      clearTimeout(timer)
      previewGeneration++
    })
    if (previous) {
      timer = setTimeout(() => void runPreview(pattern, mode, generation), 120)
    } else {
      void runPreview(pattern, mode, generation)
    }
  },
  { immediate: true },
)
</script>

<template>
  <div class="pattern-section">
    <div class="section-badge-header">
      <div class="badge-title-row">
        <svg v-if="kind === 'movie'" class="type-icon type-icon--movie" viewBox="0 0 24 24" fill="currentColor">
          <path d="M18 4l2 4h-3l-2-4h-2l2 4h-3l-2-4H8l2 4H7L5 4H4c-1.1 0-1.99.9-1.99 2L2 18c0 1.1.9 2 2 2h16c1.1 0 2-.9 2-2V4h-4z" />
        </svg>
        <svg v-else class="type-icon type-icon--tv" viewBox="0 0 24 24" fill="currentColor">
          <path d="M21 3H3c-1.1 0-2 .9-2 2v12c0 1.1.9 2 2 2h5v2h8v-2h5c1.1 0 1.99-.9 1.99-2L23 5c0-1.1-.9-2-2-2zm0 14H3V5h18v12z" />
        </svg>
        <label :for="inputId" class="pattern-heading">{{ heading }}</label>
      </div>
      <div class="pattern-status-badges">
        <span v-if="isDefault" class="spec-badge spec-badge--default">
          {{ zh ? '官方推荐标准' : 'Standard Default' }}
        </span>
        <button
          type="button"
          class="btn-reset-link"
          :disabled="isDefault"
          :title="resetLabel"
          @click="emit('update:modelValue', defaultPattern)"
        >
          <svg viewBox="0 0 24 24" fill="currentColor" width="12" height="12">
            <path d="M17.65 6.35C16.2 4.9 14.21 4 12 4c-4.42 0-7.99 3.58-7.99 8s3.57 8 7.99 8c3.73 0 6.84-2.55 7.73-6h-2.08c-.82 2.33-3.04 4-5.65 4-3.31 0-6-2.69-6-6s2.69-6 6-6c1.66 0 3.14.69 4.22 1.78L13 11h7V4l-2.35 2.35z" />
          </svg>
          <span>{{ resetLabel }}</span>
        </button>
      </div>
    </div>

    <div class="presets-row">
      <span class="presets-label">{{ zh ? '快速预设' : 'Presets' }}:</span>
      <div class="preset-chips">
        <button
          v-for="p in presets"
          :key="p.nameEn"
          type="button"
          class="preset-chip"
          :class="{ 'preset-chip--active': modelValue === p.pattern }"
          @click="emit('update:modelValue', p.pattern)"
        >
          {{ zh ? p.nameZh : p.nameEn }}
        </button>
      </div>
    </div>

    <div class="input-wrapper">
      <input
        :id="inputId"
        ref="inputRef"
        :value="modelValue"
        required
        maxlength="1024"
        class="input-control font-code pattern-input"
        :placeholder="defaultPattern"
        spellcheck="false"
        autocomplete="off"
        @input="emit('update:modelValue', ($event.target as HTMLInputElement).value)"
      />
    </div>

    <div class="rename-assist" :aria-label="zh ? '占位符插入选项' : 'Token insertion options'">
      <div class="rename-assist__choice">
        <span class="tokens-title">{{ zh ? '插入方式' : 'Token insertion' }}</span>
        <button type="button" class="assist-choice" :aria-pressed="insertionMode === 'required'" @click="emit('update:insertionMode', 'required')">{{ zh ? '必需值' : 'Required value' }}</button>
        <button type="button" class="assist-choice" :aria-pressed="insertionMode === 'optional'" @click="emit('update:insertionMode', 'optional')">{{ zh ? '缺失时省略' : 'Omit when missing' }}</button>
      </div>
      <div v-if="insertionMode === 'optional'" class="rename-assist__affixes">
        <label>{{ zh ? '前缀' : 'Prefix' }} <input :value="insertionPrefix" maxlength="80" @input="emit('update:insertionPrefix', ($event.target as HTMLInputElement).value)" /></label>
        <label>{{ zh ? '后缀' : 'Suffix' }} <input :value="insertionSuffix" maxlength="80" @input="emit('update:insertionSuffix', ($event.target as HTMLInputElement).value)" /></label>
      </div>
    </div>

    <div class="tokens-container">
      <div class="tokens-header">
        <span class="tokens-title">{{ zh ? '可用占位符（点击快速插入）' : 'Available Tokens (Click to insert)' }}</span>
      </div>
      <div class="tokens-grid">
        <button
          v-for="item in tokens"
          :key="item.token"
          type="button"
          class="token-btn font-code"
          :class="`token-btn--${item.category}`"
          :title="`${zh ? item.nameZh : item.nameEn} (例: ${item.example})`"
          @click="insertToken(item.token)"
        >
          <span class="token-text">{{ '${' + item.token + '}' }}</span>
          <span class="token-sub">{{ zh ? item.nameZh : item.nameEn }}</span>
        </button>
      </div>
    </div>

    <div class="preview-box">
      <div class="preview-header">
        <span class="preview-tag">
          <svg viewBox="0 0 24 24" fill="currentColor" width="12" height="12">
            <path d="M12 4.5C7 4.5 2.73 7.61 1 12c1.73 4.39 6 7.5 11 7.5s9.27-3.11 11-7.5c-1.73-4.39-6-7.5-11-7.5zM12 17c-2.76 0-5-2.24-5-5s2.24-5 5-5 5 2.24 5 5-2.24 5-5 5zm0-8c-1.66 0-3 1.34-3 3s1.34 3 3 3 3-1.34 3-3-1.34-3-3-3z"/>
          </svg>
          {{ previewTitle }}
        </span>
      </div>
      <div class="rename-assist__choice sample-switch">
        <span class="tokens-title">{{ zh ? '示例数据' : 'Sample data' }}</span>
        <button type="button" class="assist-choice" :aria-pressed="sampleMode === 'complete'" @click="emit('update:sampleMode', 'complete')">{{ zh ? '完整数据' : 'Complete data' }}</button>
        <button type="button" class="assist-choice" :aria-pressed="sampleMode === 'missingOptional'" @click="emit('update:sampleMode', 'missingOptional')">{{ zh ? '缺失可选值' : 'Missing optional data' }}</button>
        <span class="sample-note">{{ zh ? '由服务端规则实时计算，仅为模拟' : 'Server-evaluated simulation only' }}</span>
      </div>
      <div class="preview-content font-code">
        <span v-if="!preview" class="sample-note">{{ zh ? '正在计算预览…' : 'Evaluating preview…' }}</span>
        <template v-else>
          <span v-if="preview.ok && preview.folder" class="preview-dir">📁 {{ previewRoot }}/{{ preview.folder }}</span>
          <span v-if="!preview.ok" class="preview-file preview-error">⚠ {{ preview.error }}</span>
          <span v-else class="preview-file">📄 {{ preview.filename }}.mkv</span>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pattern-section { display: flex; flex-direction: column; gap: 12px; }
.section-badge-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px; }
.badge-title-row { display: flex; align-items: center; gap: 8px; }
.type-icon { width: 18px; height: 18px; }
.type-icon--movie { color: var(--primary, #c0c1ff); }
.type-icon--tv { color: var(--secondary, #4edea3); }
.pattern-heading { font-size: 14px; font-weight: 700; color: var(--on-surface, #dce1fb); margin: 0; letter-spacing: -0.01em; cursor: pointer; }
.pattern-status-badges { display: flex; align-items: center; gap: 8px; }
.spec-badge--default { background: rgba(78, 222, 163, 0.12); color: var(--secondary, #4edea3); border-color: rgba(78, 222, 163, 0.3); font-size: 10px; font-weight: 600; padding: 2px 6px; }
.btn-reset-link { background: transparent; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); padding: 3px 8px; font-size: 11px; color: var(--on-surface-variant, #c7c4d7); display: inline-flex; align-items: center; gap: 4px; cursor: pointer; transition: all 0.15s ease; }
.btn-reset-link:hover:not(:disabled) { background: var(--surface-container-high, #23293c); color: var(--on-surface, #dce1fb); border-color: var(--outline, #908fa0); }
.btn-reset-link:disabled { opacity: 0.4; cursor: not-allowed; }
.presets-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.presets-label { font-size: 11px; font-weight: 600; color: var(--outline, #908fa0); text-transform: uppercase; letter-spacing: 0.05em; font-family: var(--font-data, monospace); }
.preset-chips { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.preset-chip { background: var(--surface-container-low, #151b2d); border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); color: var(--on-surface-variant, #c7c4d7); padding: 3px 8px; font-size: 11px; cursor: pointer; transition: all 0.15s ease; }
.preset-chip:hover { background: var(--surface-container-high, #23293c); color: var(--on-surface, #dce1fb); border-color: var(--primary, #c0c1ff); }
.preset-chip--active { background: rgba(192, 193, 255, 0.12); border-color: var(--primary, #c0c1ff); color: var(--primary, #c0c1ff); font-weight: 600; }
.input-wrapper { width: 100%; }
.input-control { width: 100%; height: 40px; padding: 0 14px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); background: var(--surface-container-lowest, #070d1f); color: var(--on-surface, #dce1fb); font-size: 13px; outline: none; box-sizing: border-box; transition: all 0.15s ease; }
.input-control:focus { border-color: var(--primary, #c0c1ff); box-shadow: 0 0 0 2px rgba(192, 193, 255, 0.15); }
.font-code { font-family: var(--font-data, monospace); }
.rename-assist { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 16px; padding: 8px 10px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); background: var(--surface-container-low, #151b2d); color: var(--on-surface-variant, #c7c4d7); font-size: 11px; }
.rename-assist__choice, .rename-assist__affixes { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; }
.rename-assist label { display: inline-flex; align-items: center; gap: 4px; }
.assist-choice { border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); padding: 3px 7px; background: transparent; color: var(--on-surface-variant, #c7c4d7); cursor: pointer; }
.assist-choice[aria-pressed='true'] { border-color: var(--primary, #c0c1ff); color: var(--primary, #c0c1ff); }
.rename-assist__affixes input { min-width: 70px; width: 100px; height: 26px; padding: 0 6px; border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); background: var(--surface-container-lowest, #070d1f); color: var(--on-surface, #dce1fb); font-family: var(--font-data, monospace); }
.sample-switch { margin: 10px 0; border: 0; padding: 0; background: transparent; }
.sample-note { color: var(--outline, #908fa0); font-style: italic; }
.preview-error { color: var(--error, #ffb4ab); }
.tokens-container { display: flex; flex-direction: column; gap: 8px; background: var(--surface-container-low, #151b2d); border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); padding: 10px 12px; }
.tokens-header { display: flex; align-items: center; justify-content: space-between; }
.tokens-title { font-size: 11px; font-weight: 600; color: var(--outline, #908fa0); letter-spacing: 0.04em; text-transform: uppercase; }
.tokens-grid { display: flex; flex-wrap: wrap; gap: 6px; }
.token-btn { display: inline-flex; flex-direction: column; align-items: flex-start; padding: 4px 8px; background: var(--surface-container, #191f31); border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); cursor: pointer; text-align: left; transition: all 0.15s ease; user-select: none; }
.token-btn:hover { background: var(--surface-container-high, #23293c); transform: translateY(-1px); box-shadow: 0 2px 6px rgba(0, 0, 0, 0.25); }
.token-text { font-size: 11px; font-weight: 600; line-height: 1.2; }
.token-sub { font-size: 9px; color: var(--outline, #908fa0); font-family: var(--font-body, sans-serif); line-height: 1.2; margin-top: 1px; }
.token-btn--id { border-left: 2px solid var(--secondary, #4edea3); }
.token-btn--id .token-text { color: var(--secondary, #4edea3); }
.token-btn--id:hover { border-color: var(--secondary, #4edea3); }
.token-btn--number { border-left: 2px solid var(--tertiary, #ffb95f); }
.token-btn--number .token-text { color: var(--tertiary, #ffb95f); }
.token-btn--number:hover { border-color: var(--tertiary, #ffb95f); }
.token-btn--spec { border-left: 2px solid var(--primary, #c0c1ff); }
.token-btn--spec .token-text { color: var(--primary, #c0c1ff); }
.token-btn--spec:hover { border-color: var(--primary, #c0c1ff); }
.token-btn--other { border-left: 2px solid var(--on-surface-variant, #c7c4d7); }
.token-btn--other .token-text { color: var(--on-surface-variant, #c7c4d7); }
.token-btn--other:hover { border-color: var(--on-surface, #dce1fb); }
.preview-box { background: var(--surface-container-lowest, #070d1f); border: 1px dashed var(--outline-variant, #2e3447); border-radius: var(--radius-sm, 0.25rem); padding: 10px 14px; display: flex; flex-direction: column; gap: 4px; }
.preview-header { display: flex; align-items: center; }
.preview-tag { display: inline-flex; align-items: center; gap: 4px; font-size: 10px; font-weight: 700; text-transform: uppercase; letter-spacing: 0.05em; color: var(--outline, #908fa0); }
.preview-content { display: flex; flex-direction: column; font-size: 12px; gap: 2px; line-height: 1.4; word-break: break-all; }
.preview-dir { color: var(--tertiary, #ffb95f); }
.preview-file { color: var(--secondary, #4edea3); font-weight: 600; }
@media (max-width: 768px) {
  .rename-assist .assist-choice, .sample-switch .assist-choice { min-height: 44px; padding: 9px 10px; }
  .rename-assist__affixes input { height: 44px; min-height: 44px; }
}
@media (max-width: 760px) {
  .section-badge-header { flex-direction: column; align-items: flex-start; gap: 6px; }
  .pattern-status-badges { width: 100%; justify-content: space-between; }
  .presets-row { flex-direction: column; align-items: flex-start; }
  .tokens-grid { gap: 4px; }
  .token-btn { flex: 1 1 calc(50% - 4px); min-width: 120px; }
}
@media (max-width: 700px) {
  .rename-assist__choice, .rename-assist__affixes { width: 100%; }
  .rename-assist__affixes label { flex: 1 1 140px; min-height: 44px; }
}
</style>
