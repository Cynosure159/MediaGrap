import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useOperations } from './useOperations'
import * as api from '@/api/library'

vi.mock('@/api/library', () => ({
  jobs: vi.fn(), auditEntries: vi.fn(), operationsStatus: vi.fn(), cancelJob: vi.fn(), retryJob: vi.fn(),
}))

describe('useOperations', () => {
  beforeEach(() => vi.clearAllMocks())

  it('loads real operation datasets together', async () => {
    vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    vi.mocked(api.auditEntries).mockResolvedValue({ items: [] })
    vi.mocked(api.operationsStatus).mockResolvedValue({
      application: { name: 'MediaGrap', version: 'v1', commit: 'abc', builtAt: '' },
      database: { ready: true, latestMigration: '0012', sizeBytes: 1, walMode: true, journalMode: 'wal' },
      cache: { path: 'cache', available: true, writable: true, usedBytes: 0 },
      mounts: [], providers: [], network: { proxyConfigured: false, noProxyConfigured: false }, connectionTests: {},
    })
    const operations = useOperations(() => 'csrf')
    await operations.refreshAll()
    expect(operations.status.value?.database.latestMigration).toBe('0012')
    expect(operations.error.value).toBeNull()
  })

  it('refreshes jobs after retry', async () => {
    vi.mocked(api.retryJob).mockResolvedValue({ id: 4, state: 'queued', progressCurrent: 0, message: '', errorMessage: '' })
    vi.mocked(api.jobs).mockResolvedValue({ items: [{ id: 4, state: 'queued', progressCurrent: 0, message: '', errorMessage: '' }] })
    const operations = useOperations(() => 'csrf')
    await operations.retry(4)
    expect(api.retryJob).toHaveBeenCalledWith('csrf', 4)
    expect(operations.jobs.value[0].state).toBe('queued')
  })

  describe('event stream', () => {
    type Listener = () => void
    class FakeEventSource {
      static instances: FakeEventSource[] = []
      readonly listeners = new Map<string, Listener[]>()
      closed = false
      onopen: (() => void) | null = null
      onerror: (() => void) | null = null
      constructor(readonly url: string) {
        FakeEventSource.instances.push(this)
      }
      addEventListener(type: string, listener: Listener) {
        this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener])
      }
      emit(type: string) {
        for (const listener of this.listeners.get(type) ?? []) listener()
      }
      close() {
        this.closed = true
      }
    }

    function deferred<T>() {
      let resolve!: (value: T) => void
      const promise = new Promise<T>((resolvePromise) => { resolve = resolvePromise })
      return { promise, resolve }
    }

    beforeEach(() => {
      vi.useFakeTimers()
      FakeEventSource.instances = []
      vi.stubGlobal('EventSource', FakeEventSource)
      vi.mocked(api.jobs).mockResolvedValue({ items: [] })
    })

    afterEach(() => {
      vi.clearAllTimers()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    })

    it('coalesces SSE job bursts into bounded refreshes and aborts on disconnect', async () => {
      const pending = deferred<Awaited<ReturnType<typeof api.jobs>>>()
      vi.mocked(api.jobs).mockReturnValueOnce(pending.promise)
      const operations = useOperations(() => 'csrf')
      operations.connect()
      const source = FakeEventSource.instances[0]

      for (let index = 0; index < 30; index++) source.emit('job')
      await vi.advanceTimersByTimeAsync(150)
      expect(api.jobs).toHaveBeenCalledTimes(1)

      for (let index = 0; index < 30; index++) source.emit('job')
      await vi.advanceTimersByTimeAsync(150)
      expect(api.jobs).toHaveBeenCalledTimes(1)

      const signal = vi.mocked(api.jobs).mock.calls[0][0] as AbortSignal
      pending.resolve({ items: [] })
      await vi.advanceTimersByTimeAsync(0)
      expect(api.jobs).toHaveBeenCalledTimes(2)
      expect(vi.mocked(api.jobs).mock.calls.every((call) => call[0] instanceof AbortSignal)).toBe(true)

      const inFlight = deferred<Awaited<ReturnType<typeof api.jobs>>>()
      vi.mocked(api.jobs).mockReturnValueOnce(inFlight.promise)
      source.emit('job')
      await vi.advanceTimersByTimeAsync(150)
      const inFlightSignal = vi.mocked(api.jobs).mock.calls[2][0] as AbortSignal
      operations.disconnect()
      expect(source.closed).toBe(true)
      expect(inFlightSignal.aborted).toBe(true)
      inFlight.resolve({ items: [] })
      await vi.advanceTimersByTimeAsync(0)
      expect(operations.error.value).toBeNull()
      expect(signal.aborted).toBe(false)
    })

    it('does not open an EventSource after disposal', () => {
      const scope = effectScope()
      const operations = scope.run(() => useOperations(() => 'csrf'))!
      scope.stop()
      operations.connect()
      expect(FakeEventSource.instances).toHaveLength(0)
    })
  })
})
