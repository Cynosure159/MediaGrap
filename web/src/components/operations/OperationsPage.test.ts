import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import OperationsPage from './OperationsPage.vue'
import { router } from '@/router'

vi.mock('@/api/library', () => ({
  jobs: vi.fn(),
  auditEntries: vi.fn(),
  operationsStatus: vi.fn(),
  cancelJob: vi.fn(),
  retryJob: vi.fn(),
  testConnection: vi.fn(),
  scanWorkItems: vi.fn(),
  updateScanWorkItem: vi.fn(),
}))

class FakeEventSource {
  static instances: FakeEventSource[] = []
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  closed = false
  constructor(readonly url: string) {
    FakeEventSource.instances.push(this)
  }
  addEventListener() {}
  close() {
    this.closed = true
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise
    reject = rejectPromise
  })
  return { promise, resolve, reject }
}

const status: api.OperationsStatus = {
  application: { name: 'MediaGrap', version: 'v1', commit: 'abc', builtAt: '' },
  database: { ready: true, latestMigration: '1', sizeBytes: 1, walMode: true, journalMode: 'wal' },
  cache: { path: 'cache', available: true, writable: true, usedBytes: 0 },
  mounts: [],
  providers: [],
  network: { proxyConfigured: false, noProxyConfigured: false },
  connectionTests: {},
}

describe('OperationsPage lifecycle', () => {
  beforeEach(() => {
    FakeEventSource.instances = []
    vi.stubGlobal('EventSource', FakeEventSource)
  })

  afterEach(() => {
    vi.clearAllMocks()
    vi.unstubAllGlobals()
  })

  it('does not connect or leak a stream when unmounted during refreshAll', async () => {
    const pendingJobs = deferred<{ items: api.Job[] }>()
    const pendingAudits = deferred<{ items: api.AuditEntry[] }>()
    const pendingStatus = deferred<api.OperationsStatus>()
    vi.mocked(api.jobs).mockReturnValue(pendingJobs.promise)
    vi.mocked(api.auditEntries).mockReturnValue(pendingAudits.promise)
    vi.mocked(api.operationsStatus).mockReturnValue(pendingStatus.promise)

    const wrapper = mount(OperationsPage, {
      props: { csrfToken: '', labels: {} },
      global: { stubs: { JobCenter: true, AuditCenter: true, SystemStatusPanel: true } },
    })
    wrapper.unmount()

    pendingJobs.resolve({ items: [] })
    pendingAudits.resolve({ items: [] })
    pendingStatus.resolve(status)
    await flushPromises()

    expect(FakeEventSource.instances).toHaveLength(0)
  })

  it('connects once the initial refresh completes while mounted', async () => {
    vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    vi.mocked(api.auditEntries).mockResolvedValue({ items: [] })
    vi.mocked(api.operationsStatus).mockResolvedValue(status)

    const wrapper = mount(OperationsPage, {
      props: { csrfToken: '', labels: {} },
      global: { stubs: { JobCenter: true, AuditCenter: true, SystemStatusPanel: true } },
    })
    await flushPromises()

    expect(FakeEventSource.instances).toHaveLength(1)
    expect(FakeEventSource.instances[0].url).toBe('/api/v1/jobs/events')
    wrapper.unmount()
    expect(FakeEventSource.instances[0].closed).toBe(true)
  })

  it('opens a scan item with its source and reason filter in the library route', async () => {
    await router.push('/jobs?scan=7&sourceId=3&changeType=added&reason=nfo_missing')
    vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    vi.mocked(api.auditEntries).mockResolvedValue({ items: [] })
    vi.mocked(api.operationsStatus).mockResolvedValue(status)
    const wrapper = mount(OperationsPage, {
      props: { csrfToken: 'csrf', labels: {} },
      global: {
        plugins: [router],
        stubs: {
          JobCenter: true,
          AuditCenter: true,
          SystemStatusPanel: true,
          ScanWorkPanel: { name: 'ScanWorkPanel', emits: ['open'], template: '<div />' },
        },
      },
    })
    await flushPromises()
    wrapper.getComponent({ name: 'ScanWorkPanel' }).vm.$emit('open', {
      id: 11,
      scanId: 7,
      sourceId: 3,
      mediaItemId: 42,
      changeType: 'added',
      reasons: ['nfo_missing'],
      affectedFiles: ['Movie.mkv'],
      nextAction: 'write_nfo',
      status: 'pending',
      attempt: 0,
      title: 'Movie',
      relativePath: 'Movie.mkv',
      missing: false,
      createdAt: '',
      updatedAt: '',
    })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/movies?movie=42&todo=11&todoScan=7&todoSource=3&todoChange=added&todoReason=nfo_missing&tab=nfo')
    wrapper.unmount()
  })

  it('keeps missing items in the task result route for detail display', async () => {
    await router.push('/jobs?scan=7&sourceId=3&changeType=missing')
    vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    vi.mocked(api.auditEntries).mockResolvedValue({ items: [] })
    vi.mocked(api.operationsStatus).mockResolvedValue(status)
    const wrapper = mount(OperationsPage, {
      props: { csrfToken: 'csrf', labels: {} },
      global: {
        plugins: [router],
        stubs: {
          JobCenter: true,
          AuditCenter: true,
          SystemStatusPanel: true,
          ScanWorkPanel: { name: 'ScanWorkPanel', emits: ['open'], template: '<div />' },
        },
      },
    })
    await flushPromises()
    wrapper.getComponent({ name: 'ScanWorkPanel' }).vm.$emit('open', {
      id: 17,
      scanId: 7,
      sourceId: 3,
      mediaItemId: 42,
      changeType: 'missing',
      reasons: ['missing'],
      affectedFiles: ['Lost.mkv'],
      nextAction: 'verify_source',
      status: 'pending',
      attempt: 0,
      title: 'Lost movie',
      relativePath: 'Lost.mkv',
      missing: true,
      createdAt: '',
      updatedAt: '',
    })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/jobs?scan=7&sourceId=3&changeType=missing&work=17')
    wrapper.unmount()
  })

  it('keeps an item without a media id in the task result route', async () => {
    await router.push('/jobs?scan=7&sourceId=3')
    vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    vi.mocked(api.auditEntries).mockResolvedValue({ items: [] })
    vi.mocked(api.operationsStatus).mockResolvedValue(status)
    const wrapper = mount(OperationsPage, {
      props: { csrfToken: 'csrf', labels: {} },
      global: {
        plugins: [router],
        stubs: {
          JobCenter: true,
          AuditCenter: true,
          SystemStatusPanel: true,
          ScanWorkPanel: { name: 'ScanWorkPanel', emits: ['open'], template: '<div />' },
        },
      },
    })
    await flushPromises()
    wrapper.getComponent({ name: 'ScanWorkPanel' }).vm.$emit('open', {
      id: 18,
      scanId: 7,
      sourceId: 3,
      changeType: 'missing',
      reasons: ['missing'],
      affectedFiles: ['Gone.mkv'],
      nextAction: 'verify_source',
      status: 'pending',
      attempt: 0,
      title: '',
      relativePath: 'Gone.mkv',
      missing: false,
      mediaKind: 'movie',
      scope: 'movie',
      createdAt: '',
      updatedAt: '',
    })
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/jobs?scan=7&sourceId=3&changeType=missing&work=18')
    wrapper.unmount()
  })
})
