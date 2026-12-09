<script setup lang="ts">
import { ref } from 'vue'
import { applyRelocation, job, missingPaths, relocationPreview, startRelocation } from '@/api/library'
import type { Source, RelocationPreview } from '@/api/library'

const props = defineProps<{ source: Source; labels: Record<string, string>; csrfToken: string }>()
const emit = defineEmits<{ relocated: [] }>()
const target = ref('')
const preview = ref<RelocationPreview>()
const pending = ref<number>()
const page = ref<Awaited<ReturnType<typeof missingPaths>>>()
const busy = ref(false)
const message = ref('')

async function run(action: () => Promise<void>) {
  busy.value = true
  message.value = ''
  try { await action() }
  catch (error) { message.value = error instanceof Error ? error.message : String(error) }
  finally { busy.value = false }
}
async function list(after = 0) { page.value = await missingPaths(props.source.id, after) }
async function start() {
  preview.value = undefined
  const queued = await startRelocation(props.source.id, target.value, props.csrfToken)
  pending.value = queued.id
  message.value = `#${queued.id} · ${props.labels.jobState_queued}`
}
async function load() {
  preview.value = undefined
  if (pending.value) {
    const current = await job(pending.value)
    if (current.state !== 'succeeded') {
      message.value = `#${current.id} · ${props.labels[`jobState_${current.state}`] || current.state} ${current.errorMessage || ''}`
      if (current.state !== 'queued' && current.state !== 'running') pending.value = undefined
      return
    }
  }
  preview.value = await relocationPreview(props.source.id)
  target.value = preview.value.newRoot
  pending.value = undefined
}
async function apply() {
  if (!preview.value) return
  const result = await applyRelocation(props.source.id, preview.value.jobId, props.csrfToken)
  preview.value = undefined
  page.value = undefined
  target.value = ''
  message.value = `${props.labels.relocationDone} #${result.scanId}`
  emit('relocated')
}
</script>

<template>
  <details class="maintenance">
    <summary>{{ labels.maintenance }}</summary>
    <fieldset :disabled="busy">
      <button class="btn btn-outline btn-sm" @click="run(() => list())">{{ labels.missingFiles }}</button>
      <template v-if="page">
        <ul v-if="page.items.length"><li v-for="item in page.items" :key="item.id"><code>{{ item.path }}</code></li></ul>
        <p v-else>{{ labels.emptyMissing }}</p>
        <button v-if="page.next" class="btn btn-outline btn-sm" @click="run(() => list(page!.next))">{{ labels.nextMissing }}</button>
      </template>
      <label>{{ labels.migrationPath }} <input v-model="target" @input="preview = undefined; pending = undefined" /></label>
      <div class="actions">
        <button class="btn btn-outline btn-sm" :disabled="!target.trim() || !!pending" @click="run(start)">{{ labels.previewRoot }}</button>
        <button class="btn btn-outline btn-sm" @click="run(load)">{{ labels.loadPreview }}</button>
      </div>
      <template v-if="preview">
        <p><code>{{ preview.oldRoot }} → {{ preview.newRoot }}</code></p>
        <p>{{ labels.foundPaths }} {{ preview.found }} · {{ labels.missingPaths }} {{ preview.absent }}</p>
        <ul v-if="preview.missingExamples.length"><li v-for="path in preview.missingExamples" :key="path"><code>{{ path }}</code></li></ul>
        <button class="btn btn-outline btn-sm" @click="run(apply)">{{ labels.applyRoot }}</button>
      </template>
      <p v-if="message" role="status">{{ message }}</p>
    </fieldset>
  </details>
</template>

<style scoped>
.maintenance { padding: 10px 16px; overflow-wrap: anywhere; }
summary { cursor: pointer; }
fieldset { border: 0; padding: 12px 0; display: grid; gap: 10px; justify-items: start; min-width: 0; }
.actions { display: flex; flex-wrap: wrap; gap: 8px; }
ul { max-height: 14rem; overflow: auto; padding-inline-start: 1.5rem; }
p, ul { margin: 0; }
input { max-width: 100%; }
</style>
