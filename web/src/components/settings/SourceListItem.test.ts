import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import SourceListItem from './SourceListItem.vue'

const source = {
  id: 4,
  name: '家庭剧集',
  rootPath: '/media',
  sourceType: 'tv' as const,
  enabled: true,
  itemCount: 1,
  writable: false,
  permissions: 'dr-xr-xr-x',
  recognitionExamples: [{
    path: 'Show/Season 01/01.mkv',
    resultKey: 'tv_candidate',
    result: 'TV candidate · Season 01 · Episode 01',
    confidence: 'candidate',
  }],
  exclusionRules: [],
  scanMode: 'incremental' as const,
  scheduleEnabled: false,
  scheduleIntervalMinutes: 1440,
}

describe('source recognition examples', () => {
  it('uses localized result keys for English and Chinese labels', () => {
    const english = mount(SourceListItem, {
      props: {
        source,
        labels: {
          writable: 'Writable', readOnly: 'Read only', indexed: 'indexed', sourceTypeTV: 'TV shows',
          recognitionExamples: 'Recognition examples', recognitionResultTVCandidate: 'TV candidate',
          scanStrategy: 'Scan mode', incrementalScan: 'Incremental', fullScan: 'Full', scheduledScan: 'Scheduled',
          savePolicy: 'Save policy', scan: 'Scan', delete: 'Remove', sourceType: 'Recognition preference',
          sourceTypeMixed: 'Mixed', sourceTypeMovie: 'Movies', sourceExclusions: 'Exclusions', excludePath: 'Path',
          excludeName: 'Name', addExclusion: 'Add', saveDiscovery: 'Save recognition',
        },
      },
    })
    expect(english.text()).toContain('TV candidate')

    const chinese = mount(SourceListItem, {
      props: {
        source,
        labels: {
          writable: '可写', readOnly: '只读', indexed: '已索引', sourceTypeTV: '剧集',
          recognitionExamples: '识别示例', recognitionResultTVCandidate: '剧集候选',
          scanStrategy: '扫描模式', incrementalScan: '增量', fullScan: '全量', scheduledScan: '定时',
          savePolicy: '保存策略', scan: '扫描', delete: '删除', sourceType: '识别偏好',
          sourceTypeMixed: '混合', sourceTypeMovie: '电影', sourceExclusions: '排除规则', excludePath: '路径',
          excludeName: '名称', addExclusion: '添加', saveDiscovery: '保存识别',
        },
      },
    })
    expect(chinese.text()).toContain('剧集候选')
    expect(chinese.text()).not.toContain('TV candidate')
  })
})
