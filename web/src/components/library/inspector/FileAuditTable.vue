<script setup lang="ts">
import type { FileAuditEntry } from '@/api/types'
import { formatFileSize } from './formatFileSize'

const props = defineProps<{
  files: ReadonlyArray<FileAuditEntry>
  labels: Record<string, string>
  supplemental?: boolean
}>()

function warningLabel(warning: string): string {
  return props.labels[`audit_${warning}`] || warning.replaceAll('_', ' ')
}

function formatModifiedAt(value: string): string {
  if (!value) return '—'
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value))
}
</script>

<template>
  <div class="audit-table-wrap">
    <table class="audit-table" :class="{ 'supplemental-table': supplemental }">
      <thead>
        <tr>
          <th>{{ labels.type }}</th>
          <th>{{ labels.path }}</th>
          <th>{{ labels.size }}</th>
          <th v-if="!supplemental">{{ labels.mimeType }}</th>
          <th>{{ labels.modifiedAt }}</th>
          <th v-if="!supplemental">{{ labels.permissions }}</th>
          <th v-if="!supplemental">{{ labels.status }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="file in files" :key="file.relativePath" :class="{ 'audit-row--warning': !supplemental && file.warnings.length }">
          <td>
            <span class="spec-badge font-code">
              {{ supplemental ? labels[file.kind] || file.kind : file.kind.toUpperCase() }}
            </span>
          </td>
          <td class="audit-path font-code" :title="file.relativePath">{{ file.relativePath }}</td>
          <td class="font-code">{{ formatFileSize(file.size) }}</td>
          <td v-if="!supplemental" class="font-code">{{ file.mimeType || '—' }}</td>
          <td class="font-code">{{ formatModifiedAt(file.modifiedAt) }}</td>
          <td v-if="!supplemental" class="font-code">{{ file.permissions || '—' }}</td>
          <td v-if="!supplemental">
            <span v-if="!file.warnings.length" class="status-ok font-code">{{ labels.valid }}</span>
            <span v-for="warning in file.warnings" :key="warning" class="warning-chip font-code">{{ warningLabel(warning) }}</span>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.audit-table-wrap { overflow-x: auto; }
.audit-table { width: 100%; border-collapse: collapse; font-size: 11px; text-align: left; }
.audit-table th { padding: 6px 8px; background: var(--surface-container-low); color: var(--outline); font-weight: 600; font-size: 10px; }
.audit-table td { padding: 6px 8px; border-top: 1px solid color-mix(in srgb, var(--outline-variant) 60%, transparent); color: var(--on-surface-variant); }
.audit-row--warning { border-left: 2px solid var(--tertiary); }
.audit-path { min-width: 200px; max-width: 400px; overflow-wrap: anywhere; color: var(--on-surface) !important; }
.status-ok { color: var(--secondary); font-size: 10px; }
.warning-chip { display: inline-block; margin: 1px 3px 1px 0; border: 1px solid color-mix(in srgb, var(--tertiary) 35%, transparent); border-radius: 3px; padding: 1px 4px; color: var(--tertiary); font-size: 9px; }
</style>
