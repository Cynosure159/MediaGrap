<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { saveSettings } from '@/api/library'
import type { Settings } from '@/api/types'

const props = defineProps<{
  settings: Settings | null
  csrfToken: string
  locale: string
}>()

const emit = defineEmits<{
  saved: [settings: Settings]
}>()

const enabled = ref(false)
const url = ref('')
const apiKey = ref('')
const clearApiKey = ref(false)
const busy = ref(false)
const error = ref('')
const savedMessage = ref('')
const zh = computed(() => props.locale === 'zh-CN')

watch(() => props.settings, value => {
  if (!value) return
  enabled.value = value.jellyfinEnabled
  url.value = value.jellyfinUrl || ''
  apiKey.value = ''
  clearApiKey.value = false
}, { immediate: true })

async function save() {
  error.value = ''
  savedMessage.value = ''
  busy.value = true
  try {
    const next = await saveSettings(props.csrfToken, {
      jellyfinEnabled: enabled.value,
      jellyfinUrl: url.value,
      jellyfinApiKey: apiKey.value,
      clearJellyfinApiKey: clearApiKey.value,
    })
    apiKey.value = ''
    clearApiKey.value = false
    emit('saved', next)
    savedMessage.value = zh.value ? 'Jellyfin 设置已保存。' : 'Jellyfin settings saved.'
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : (zh.value ? '保存失败。' : 'Unable to save settings.')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="jellyfin-card card">
    <div class="jellyfin-header">
      <div>
        <p class="eyebrow">JELLYFIN</p>
        <h3>{{ zh ? '播放端定向刷新' : 'Targeted media refresh' }}</h3>
        <p class="hint">
          {{ zh ? '写入成功后只通知受影响的路径。选片浏览和播放仍由 Jellyfin 负责。' : 'Notify only the affected paths after a successful write. Jellyfin remains the browsing and playback service.' }}
        </p>
      </div>
      <label class="toggle-option">
        <input v-model="enabled" type="checkbox" :disabled="busy" />
        <span>{{ zh ? '启用' : 'Enabled' }}</span>
      </label>
    </div>

    <div class="form-grid">
      <label class="field-group">
        <span class="field-label">{{ zh ? 'Jellyfin 地址' : 'Jellyfin URL' }}</span>
        <input v-model="url" class="input-control font-code" type="url" maxlength="2048" :disabled="busy" placeholder="http://jellyfin:8096" />
      </label>
      <label class="field-group">
        <span class="field-label">{{ zh ? 'API Key' : 'API key' }}</span>
        <input v-model="apiKey" class="input-control font-code" type="password" autocomplete="new-password" :disabled="busy" :placeholder="settings?.jellyfinApiKeyConfigured ? (zh ? '已配置，留空保持' : 'Configured, leave blank to keep') : (zh ? '粘贴 Jellyfin API Key' : 'Paste a Jellyfin API key')" />
      </label>
    </div>

    <label v-if="settings?.jellyfinApiKeyConfigured" class="clear-option">
      <input v-model="clearApiKey" type="checkbox" :disabled="busy" />
      <span>{{ zh ? '清除已保存的 API Key' : 'Clear the saved API key' }}</span>
    </label>

    <p v-if="error" class="feedback feedback-error" role="alert">{{ error }}</p>
    <p v-if="savedMessage" class="feedback feedback-success" role="status">{{ savedMessage }}</p>
    <button class="btn btn-primary" type="button" :disabled="busy" @click="save">
      {{ busy ? (zh ? '保存中…' : 'Saving…') : (zh ? '保存 Jellyfin 设置' : 'Save Jellyfin settings') }}
    </button>
  </section>
</template>

<style scoped>
.jellyfin-card { padding: 20px; display: flex; flex-direction: column; gap: 16px; }
.jellyfin-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; }
.eyebrow { margin: 0 0 4px; color: var(--primary, #c0c1ff); font: 700 11px var(--font-data, monospace); letter-spacing: .06em; }
h3 { margin: 0; color: var(--on-surface, #dce1fb); font-size: 16px; }
.hint { margin: 6px 0 0; color: var(--on-surface-variant, #c7c4d7); font-size: 12px; line-height: 1.5; }
.toggle-option, .clear-option { display: inline-flex; align-items: center; gap: 8px; color: var(--on-surface, #dce1fb); font-size: 12px; cursor: pointer; }
.form-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.field-group { display: flex; flex-direction: column; gap: 6px; }
.field-label { color: var(--on-surface-variant, #c7c4d7); font-size: 11px; font-weight: 600; text-transform: uppercase; letter-spacing: .04em; }
.input-control { width: 100%; height: 36px; padding: 0 12px; border: 1px solid var(--outline-variant, #2e3447); border-radius: 4px; background: var(--surface-container-lowest, #070d1f); color: var(--on-surface, #dce1fb); outline: none; }
.font-code { font-family: var(--font-data, monospace); font-size: 11px; }
.feedback { margin: 0; font-size: 12px; }
.feedback-error { color: var(--error, #ffb4ab); }
.feedback-success { color: var(--secondary, #4edea3); }
@media (max-width: 640px) { .jellyfin-header, .form-grid { grid-template-columns: 1fr; display: grid; } }
</style>
