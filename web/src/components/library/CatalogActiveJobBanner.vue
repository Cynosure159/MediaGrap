<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import type { Job } from '@/api/library'

const props = defineProps<{
  job?: Job | null
  labels: Record<string, string>
  queuedCount?: number
  activeCount?: number
}>()

// Unit tests mount the banner without a router; keep the plain href fallback
// for those and for any future non-SPA embedding.
const router = useRouter() as ReturnType<typeof useRouter> | undefined

function openJobs(event: MouseEvent) {
  if (typeof router?.push !== 'function') return
  event.preventDefault()
  void router.push({ name: 'jobs' })
}

const total = computed(() => props.job?.progressTotal ?? 0)
const indeterminate = computed(() => {
  const job = props.job
  return !!job && (job.state === 'running' || job.state === 'queued') && total.value === 0
})
const percent = computed(() => {
  const job = props.job
  if (!job || total.value === 0) return job?.state === 'succeeded' ? 100 : 0
  return Math.min(100, Math.round((job.progressCurrent / total.value) * 100))
})
const title = computed(() => {
  const job = props.job
  if (!job) return ''
  return `${jobLabel(job.kind)} · #${job.id}`
})
const stateLabel = computed(() => {
  const job = props.job
  if (!job) return ''
  return props.labels[`jobState_${job.state}`] || capitalize(job.state)
})
const progressText = computed(() => {
  const job = props.job
  if (!job) return ''
  const current = formatCount(job.progressCurrent)
  if (indeterminate.value || total.value === 0) return countLabel('jobProcessedCount', '{count} processed', current)
  return `${current} / ${formatCount(total.value)} · ${percent.value}%`
})

function capitalize(value: string): string {
  return value ? value.charAt(0).toUpperCase() + value.slice(1) : value
}

function formatCount(value: number): string {
  return value.toLocaleString()
}

function countLabel(key: string, fallback: string, count: string): string {
  const template = props.labels[key] || fallback
  return template.includes('{count}') ? template.replace('{count}', count) : `${count} ${template}`
}

function jobLabel(kind = ''): string {
  return props.labels[`jobKind_${kind}`] || kind.replaceAll('_', ' ')
}
</script>

<template>
  <section v-if="job" class="active-job-banner" role="status" aria-live="polite">
    <div class="banner-head">
      <span
        class="job-spinner"
        :class="{ 'job-spinner--queued': job.state === 'queued' }"
        aria-hidden="true"
      ></span>
      <p class="job-title">
        {{ title }}
        <span class="job-state">{{ stateLabel }}</span>
      </p>
      <a class="job-link" href="/jobs" @click="openJobs">{{ labels.viewAllJobs || 'Job Center' }}</a>
    </div>

    <p class="job-desc">{{ job.message || labels.loading }}</p>

    <div class="job-progress">
      <div
        class="job-progress-track"
        :class="{ 'job-progress-track--indeterminate': indeterminate }"
        role="progressbar"
        :aria-label="title"
        :aria-valuemin="indeterminate ? undefined : 0"
        :aria-valuemax="indeterminate ? undefined : 100"
        :aria-valuenow="indeterminate ? undefined : percent"
        :aria-valuetext="progressText"
      >
        <span v-if="indeterminate"></span>
        <span v-else :style="{ width: `${percent}%` }"></span>
      </div>
      <span class="job-progress-text font-code">{{ progressText }}</span>
    </div>

    <p v-if="(activeCount && activeCount > 1) || queuedCount" class="job-banner-meta">
      <span v-if="activeCount && activeCount > 1">{{ countLabel('jobActiveCount', '{count} active', String(activeCount)) }}</span>
      <span v-if="queuedCount">{{ countLabel('jobQueuedCount', '{count} queued', String(queuedCount)) }}</span>
    </p>
  </section>
</template>

<style scoped>
.active-job-banner {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 7px 12px;
  background: var(--surface-container-high, #23293c);
  border-bottom: 1px solid var(--outline-variant, #2e3447);
  font-size: 11px;
  min-width: 0;
}

.banner-head {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

.job-spinner {
  flex: none;
  width: 11px;
  height: 11px;
  border: 2px solid var(--tertiary, #ffb95f);
  border-top-color: transparent;
  border-radius: 50%;
  animation: banner-spin 1s linear infinite;
}

.job-spinner--queued {
  border-color: var(--primary, #8b95ff);
  border-top-color: transparent;
}

@keyframes banner-spin {
  to { transform: rotate(360deg); }
}

.job-title {
  flex: 1;
  min-width: 0;
  margin: 0;
  display: flex;
  align-items: center;
  gap: 5px;
  font-weight: 700;
  color: var(--tertiary, #ffb95f);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.job-state {
  flex: none;
  padding: 1px 5px;
  border-radius: 999px;
  font-size: 9px;
  font-weight: 600;
  color: var(--on-surface-variant, #c7c4d7);
  background: color-mix(in srgb, var(--primary) 14%, transparent);
}

.job-link {
  flex: none;
  color: var(--primary, #8b95ff);
  font-size: 10px;
  font-weight: 600;
  text-decoration: none;
  white-space: nowrap;
}

.job-link:hover {
  text-decoration: underline;
}

.job-desc {
  margin: 0;
  color: var(--on-surface-variant, #c7c4d7);
  font-size: 10px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.job-progress {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.job-progress-track {
  flex: 1;
  height: 4px;
  min-width: 0;
  overflow: hidden;
  border-radius: 999px;
  background: var(--surface-container-lowest, #070d1f);
}

.job-progress-track span {
  display: block;
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, var(--primary, #8b95ff) 0%, var(--tertiary, #e5a54b) 100%);
  transition: width 0.3s ease;
}

.job-progress-track--indeterminate span {
  width: 38%;
  animation: banner-indeterminate 1.4s ease-in-out infinite;
  transition: none;
}

@keyframes banner-indeterminate {
  0% { transform: translateX(-100%); }
  100% { transform: translateX(300%); }
}

.job-progress-text {
  flex: none;
  font-size: 10px;
  color: var(--on-surface-variant, #c7c4d7);
  white-space: nowrap;
}

.job-banner-meta {
  display: flex;
  gap: 8px;
  margin: 0;
  font-size: 10px;
  color: var(--outline, #908fa0);
}

@media (prefers-reduced-motion: reduce) {
  .job-spinner {
    animation: none;
  }

  .job-progress-track--indeterminate span {
    width: 100%;
    animation: none;
    opacity: 0.45;
  }
}
</style>
