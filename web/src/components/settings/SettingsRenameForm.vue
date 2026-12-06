<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { saveSettings } from '@/api/library'
import type { Settings } from '@/api/types'
import { movieRenameDefault, tvRenameDefault } from '@/composables/useRenamePattern'
import RenamePatternCard, { type RenamePresetOption, type RenameTokenMeta } from './RenamePatternCard.vue'

const props = defineProps<{
  settings: Settings | null
  csrfToken: string
  locale: string
}>()

const emit = defineEmits<{
  saved: [settings: Settings]
}>()

const zh = computed(() => props.locale === 'zh-CN')

const movie = ref(movieRenameDefault)
const tv = ref(tvRenameDefault)
const busy = ref(false)
const error = ref('')
const saved = ref(false)

watch(
  () => props.settings,
  (value) => {
    movie.value = value?.movieRenamePattern ?? movieRenameDefault
    tv.value = value?.tvRenamePattern ?? tvRenameDefault
  },
  { immediate: true },
)

watch([movie, tv], () => {
  saved.value = false
})

const movieTokensMeta: RenameTokenMeta[] = [
  { token: 'title', nameZh: '中文/首选标题', nameEn: 'Primary Title', example: '盗梦空间', category: 'id' },
  { token: 'originalTitle', nameZh: '原始语言标题', nameEn: 'Original Title', example: 'Inception', category: 'id' },
  { token: 'year', nameZh: '发行年份', nameEn: 'Release Year', example: '2010', category: 'number' },
  { token: 'resolution', nameZh: '视频分辨率', nameEn: 'Resolution', example: '4K', category: 'spec' },
  { token: 'videoCodec', nameZh: '视频编码', nameEn: 'Video Codec', example: 'HEVC', category: 'spec' },
  { token: 'audioCodec', nameZh: '音频编码', nameEn: 'Audio Codec', example: 'TrueHD Atmos', category: 'spec' },
  { token: 'edition', nameZh: '版本（当前暂无可用值）', nameEn: 'Edition (currently unavailable)', example: 'Director Cut', category: 'other' },
  { token: 'imdbId', nameZh: 'IMDb 编号（当前暂无可用值）', nameEn: 'IMDb ID (currently unavailable)', example: 'tt1375666', category: 'other' },
]

const tvTokensMeta: RenameTokenMeta[] = [
  { token: 'showTitle', nameZh: '剧集主标题', nameEn: 'Show Title', example: '绝命毒师', category: 'id' },
  { token: 'showOriginalTitle', nameZh: '剧集原始名称', nameEn: 'Original Show Title', example: 'Breaking Bad', category: 'id' },
  { token: 'episodeTitle', nameZh: '本集单集标题', nameEn: 'Episode Title', example: '化学老师', category: 'id' },
  { token: 'originalTitle', nameZh: '剧集原始名称（别名）', nameEn: 'Original Show Title (alias)', example: 'Breaking Bad', category: 'id' },
  { token: 'seasonNumber', nameZh: '季号 (不补零)', nameEn: 'Season Number', example: '1', category: 'number' },
  { token: 'seasonNumberPad', nameZh: '季号 (补零 01)', nameEn: 'Padded Season (01)', example: '01', category: 'number' },
  { token: 'episodeNumber', nameZh: '集号 (不补零)', nameEn: 'Episode Number', example: '1', category: 'number' },
  { token: 'episodeNumberPad', nameZh: '集号 (补零 01)', nameEn: 'Padded Episode (01)', example: '01', category: 'number' },
  { token: 'year', nameZh: '首播年份', nameEn: 'Release Year', example: '2008', category: 'number' },
  { token: 'resolution', nameZh: '视频分辨率', nameEn: 'Resolution', example: '1080p', category: 'spec' },
  { token: 'videoCodec', nameZh: '视频编码', nameEn: 'Video Codec', example: 'H264', category: 'spec' },
  { token: 'audioCodec', nameZh: '音频编码', nameEn: 'Audio Codec', example: 'DTS-HD', category: 'spec' },
]

const moviePresets: RenamePresetOption[] = [
  { nameZh: 'Kodi / Plex 标准', nameEn: 'Kodi / Plex Standard', pattern: '${title} (${year})/${title} (${year})' },
  { nameZh: '包含规格标签', nameEn: 'With Specs Tag', pattern: '${title} (${year})/${title} (${year}) - [${resolution} ${videoCodec}]' },
  { nameZh: '仅文件名', nameEn: 'Filename Only', pattern: '${title} (${year})' },
]

const tvPresets: RenamePresetOption[] = [
  { nameZh: 'Kodi / Plex 季目录分层', nameEn: 'Kodi / Plex Season Folder', pattern: '${showTitle}/Season ${seasonNumber}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle}' },
  { nameZh: '单层扁平结构', nameEn: 'Flat Season Format', pattern: '${showTitle}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle}' },
  { nameZh: '带分辨率与编码', nameEn: 'With Resolution Tag', pattern: '${showTitle}/Season ${seasonNumber}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle} [${resolution}]' },
]

const insertionMode = ref<'required' | 'optional'>('required')
const insertionPrefix = ref(' (')
const insertionSuffix = ref(')')
const sampleMode = ref<'complete' | 'missingOptional'>('complete')

const sampleMovieData: Record<string, string> = {
  title: '盗梦空间',
  originalTitle: 'Inception',
  year: '2010',
  resolution: '4K',
  videoCodec: 'HEVC',
  audioCodec: 'TrueHD Atmos',
  edition: '',
  imdbId: '',
}
const missingMovieData: Record<string, string> = {
  ...sampleMovieData,
  resolution: '',
  videoCodec: '',
  audioCodec: '',
}

const sampleTvData: Record<string, string> = {
  showTitle: '绝命毒师',
  showOriginalTitle: 'Breaking Bad',
  seasonNumber: '1',
  seasonNumberPad: '01',
  episodeNumber: '1',
  episodeNumberPad: '01',
  episodeTitle: '化学老师',
  originalTitle: 'Breaking Bad',
  year: '2008',
  resolution: '1080p',
  videoCodec: 'H264',
  audioCodec: 'DTS-HD',
}
const missingTvData: Record<string, string> = {
  ...sampleTvData,
  resolution: '',
  videoCodec: '',
  audioCodec: '',
}

async function save() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  saved.value = false
  try {
    const result = await saveSettings(props.csrfToken, {
      movieRenamePattern: movie.value,
      tvRenamePattern: tv.value,
    })
    emit('saved', result)
    saved.value = true
  } catch (caught) {
    error.value = caught instanceof Error ? caught.message : zh.value ? '保存失败' : 'Save failed'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="rename-page-container">
    <section class="settings-card">
      <div class="card-header">
        <div class="card-header__info">
          <div class="header-tag">
            <svg class="header-icon" viewBox="0 0 24 24" fill="currentColor">
              <path d="M3 17.25V21h3.75L17.81 9.94l-3.75-3.75L3 17.25zM20.71 7.04c.39-.39.39-1.02 0-1.41l-2.34-2.34c-.39-.39-1.02-.39-1.41 0l-1.83 1.83 3.75 3.75 1.83-1.83z" />
            </svg>
            <span class="eyebrow">{{ zh ? '命名规则与模板' : 'NAMING PATTERNS & TEMPLATES' }}</span>
          </div>
          <h2 class="section-title">{{ zh ? '默认文件重命名格式' : 'Default Rename Patterns' }}</h2>
          <p class="section-hint">
            {{
              zh
                ? '配置电影与剧集新打开的文件预览所使用的默认规则。保存不会重命名文件，也不会替换已生成的方案。'
                : 'Set defaults for newly opened movie and TV file previews. Saving does not rename files or replace existing plans.'
            }}
          </p>
        </div>
      </div>

      <div class="card-body">
        <form class="settings-form" @submit.prevent="save">
          <fieldset :disabled="busy || !settings" class="form-fieldset">
            <RenamePatternCard
              v-model="movie"
              v-model:insertion-mode="insertionMode"
              v-model:insertion-prefix="insertionPrefix"
              v-model:insertion-suffix="insertionSuffix"
              v-model:sample-mode="sampleMode"
              kind="movie"
              input-id="default-movie-pattern"
              :default-pattern="movieRenameDefault"
              :heading="zh ? '电影默认重命名规则' : 'Movie Rename Pattern'"
              :reset-label="zh ? '恢复电影默认格式' : 'Reset movie pattern'"
              :preview-title="zh ? '实时路径模拟 (示例电影)' : 'Live Preview Simulation (Sample Movie)'"
              preview-root="/media/movies"
              :presets="moviePresets"
              :tokens="movieTokensMeta"
              :sample-complete="sampleMovieData"
              :sample-missing="missingMovieData"
              :csrf-token="csrfToken"
              :zh="zh"
            />

            <div class="section-divider"></div>

            <RenamePatternCard
              v-model="tv"
              v-model:insertion-mode="insertionMode"
              v-model:insertion-prefix="insertionPrefix"
              v-model:insertion-suffix="insertionSuffix"
              v-model:sample-mode="sampleMode"
              kind="tv"
              input-id="default-tv-pattern"
              :default-pattern="tvRenameDefault"
              :heading="zh ? '剧集默认重命名规则' : 'TV Show Rename Pattern'"
              :reset-label="zh ? '恢复剧集默认格式' : 'Reset TV pattern'"
              :preview-title="zh ? '实时路径模拟 (示例单集)' : 'Live Preview Simulation (Sample Episode)'"
              preview-root="/media/tv"
              :presets="tvPresets"
              :tokens="tvTokensMeta"
              :sample-complete="sampleTvData"
              :sample-missing="missingTvData"
              :csrf-token="csrfToken"
              :zh="zh"
            />

            <div class="safety-card">
              <div class="safety-icon-col">
                <svg viewBox="0 0 24 24" fill="currentColor" width="18" height="18">
                  <path d="M12 1L3 5v6c0 5.55 3.84 10.74 9 12 5.16-1.26 9-6.45 9-12V5l-9-4zm-1 6h2v2h-2V7zm0 4h2v6h-2v-6z"/>
                </svg>
              </div>
              <div class="safety-text-col">
                <h4 class="safety-title">{{ zh ? '安全机制与目录规则' : 'Safety Principles & Formatting Rules' }}</h4>
                <ul class="safety-list">
                  <li>
                    <strong>{{ zh ? '安全只读保证' : 'Safe Previews' }}:</strong>
                    {{
                      zh
                        ? '修改或保存此处的默认格式绝不会修改磁盘上的任何媒体文件。实际重命名操作需在电影或剧集详情页的「文件与安全重命名」工坊中执行 Dry-Run 预演并由您手动核准。'
                        : 'Saving default patterns will never modify files on disk. Actual renaming requires dry-run preview and manual approval in the File Audit workshop.'
                    }}
                  </li>
                  <li>
                    <strong>{{ zh ? '子目录划分' : 'Subdirectories' }}:</strong>
                    {{
                      zh
                        ? '使用正斜杠 / 分隔多级子文件夹（如 ${title} (${year})/${title}）。未使用的占位符若在媒体中缺失元数据时，预览会标记提示。'
                        : 'Use forward slashes / to define subdirectories. Missing metadata will be flagged during individual media preview.'
                    }}
                  </li>
                  <li>
                    <strong>{{ zh ? '文件扩展名' : 'Extensions' }}:</strong>
                    {{
                      zh
                        ? '主视频文件的扩展名（如 .mkv, .mp4）及同名伴随文件（.nfo, .srt, poster.jpg 等）将由重命名规划引擎自动继承与同步处理。'
                        : 'Original video extensions and companion files (.nfo, subtitles, posters) are preserved and moved automatically.'
                    }}
                  </li>
                </ul>
              </div>
            </div>

            <div class="form-actions-row">
              <button
                type="submit"
                class="btn btn-primary save-btn"
                :disabled="!movie.trim() || !tv.trim() || busy"
              >
                <svg v-if="busy" viewBox="0 0 24 24" fill="currentColor" width="16" height="16" class="spin-slow">
                  <path d="M12 4V1L8 5l4 4V6c3.31 0 6 2.69 6 6 0 1.01-.25 1.97-.7 2.8l1.46 1.46C19.54 15.03 20 13.57 20 12c0-4.42-3.58-8-8-8zm0 14c-3.31 0-6-2.69-6-6 0-1.01.25-1.97.7-2.8L5.24 7.74C4.46 8.97 4 10.43 4 12c0 4.42 3.58 8 8 8v3l4-4-4-4v3z" />
                </svg>
                <svg v-else viewBox="0 0 24 24" fill="currentColor" width="16" height="16">
                  <path d="M17 3H5c-1.11 0-2 .9-2 2v14c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2V7l-4-4zm2 16H5V5h11.17L19 7.83V19zm-7-7c-1.66 0-3 1.34-3 3s1.34 3 3 3 3-1.34 3-3-1.34-3-3-3zM6 6h9v4H6z" />
                </svg>
                <span>{{ busy ? (zh ? '正在保存…' : 'Saving…') : (zh ? '保存默认格式' : 'Save Default Patterns') }}</span>
              </button>
            </div>
          </fieldset>
        </form>

        <div v-if="error" class="feedback-alert feedback-alert--error" role="alert">
          <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16">
            <path d="M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm1 15h-2v-2h2v2zm0-4h-2V7h2v6z"/>
          </svg>
          <span>{{ error }}</span>
        </div>

        <div v-if="saved" class="feedback-alert feedback-alert--success" role="status">
          <svg viewBox="0 0 24 24" fill="currentColor" width="16" height="16">
            <path d="M9 16.17L4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z"/>
          </svg>
          <span>{{ zh ? '默认重命名格式已成功保存' : 'Default rename patterns saved successfully' }}</span>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.rename-page-container { display: flex; flex-direction: column; gap: 20px; width: 100%; }
.settings-card { background: var(--surface-container, #191f31); border: 1px solid var(--outline-variant, #2e3447); border-radius: var(--radius-xl, 0.75rem); overflow: hidden; box-shadow: 0 4px 20px rgba(0, 0, 0, 0.2); }
.card-header { padding: 20px 24px; border-bottom: 1px solid var(--outline-variant, #2e3447); background: var(--surface-container-high, #23293c); }
.card-header__info { display: flex; flex-direction: column; gap: 6px; }
.header-tag { display: inline-flex; align-items: center; gap: 6px; color: var(--primary, #c0c1ff); }
.header-icon { width: 14px; height: 14px; }
.eyebrow { margin: 0; font-family: var(--font-data, monospace); font-size: 11px; font-weight: 700; letter-spacing: 0.06em; text-transform: uppercase; color: var(--primary, #c0c1ff); }
.section-title { margin: 0; color: var(--on-surface, #dce1fb); font-size: 18px; font-weight: 700; line-height: 1.3; letter-spacing: -0.01em; }
.section-hint { margin: 0; font-size: 13px; color: var(--on-surface-variant, #c7c4d7); line-height: 1.5; }
.card-body { padding: 24px; }
.settings-form { display: flex; flex-direction: column; width: 100%; }
.form-fieldset { border: 0; padding: 0; margin: 0; min-width: 0; display: flex; flex-direction: column; gap: 24px; }
.form-fieldset:disabled { opacity: 0.6; pointer-events: none; }
.section-divider { height: 1px; background: var(--outline-variant, #2e3447); margin: 4px 0; }
.safety-card { display: flex; gap: 12px; background: rgba(35, 41, 60, 0.6); border: 1px solid var(--outline-variant, #2e3447); border-left: 3px solid var(--primary, #c0c1ff); border-radius: var(--radius-sm, 0.25rem); padding: 14px 16px; }
.safety-icon-col { color: var(--primary, #c0c1ff); flex-shrink: 0; margin-top: 2px; }
.safety-text-col { display: flex; flex-direction: column; gap: 6px; }
.safety-title { margin: 0; font-size: 12px; font-weight: 700; color: var(--on-surface, #dce1fb); text-transform: uppercase; letter-spacing: 0.04em; }
.safety-list { margin: 0; padding-left: 16px; display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--on-surface-variant, #c7c4d7); line-height: 1.5; }
.safety-list strong { color: var(--on-surface, #dce1fb); }
.form-actions-row { display: flex; align-items: center; justify-content: flex-start; padding-top: 4px; }
.save-btn { display: inline-flex; align-items: center; gap: 8px; height: 38px; padding: 0 20px; font-weight: 600; font-size: 13px; }
.feedback-alert { display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: var(--radius-sm, 0.25rem); font-size: 13px; margin-top: 14px; }
.feedback-alert--error { background: rgba(244, 63, 94, 0.12); border: 1px solid rgba(244, 63, 94, 0.35); color: var(--error, #ffb4ab); }
.feedback-alert--success { background: rgba(78, 222, 163, 0.12); border: 1px solid rgba(78, 222, 163, 0.35); color: var(--secondary, #4edea3); }
.spin-slow { animation: spin 1s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
@media (max-width: 760px) {
  .card-body, .card-header { padding: 16px; }
  .safety-card { flex-direction: column; gap: 8px; }
}
</style>
