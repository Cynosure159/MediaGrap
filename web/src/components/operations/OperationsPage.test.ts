import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import * as api from '@/api/library'
import OperationsPage from './OperationsPage.vue'

vi.mock('@/api/library', () => ({
  jobs: vi.fn(),
  auditEntries: vi.fn(),
  operationsStatus: vi.fn(),
  cancelJob: vi.fn(),
  retryJob: vi.fn(),
  testConnection: vi.fn(),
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
})
