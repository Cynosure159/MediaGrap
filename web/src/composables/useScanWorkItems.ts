import * as api from '@/api/library'
import type { ScanWorkItem, ScanWorkPage } from '@/api/types'

type ScanWorkQuery = Parameters<typeof api.scanWorkItems>[0]

export interface AllScanWorkItems {
  items: ScanWorkItem[]
  total: number
  summary: ScanWorkPage['summary']
}

export async function loadAllScanWorkItems(query: ScanWorkQuery, signal?: AbortSignal): Promise<AllScanWorkItems> {
  const items: ScanWorkItem[] = []
  let after = query.after ?? 0
  let page: ScanWorkPage | undefined
  do {
    page = await api.scanWorkItems({ ...query, after, limit: 50 }, signal)
    items.push(...page.items)
    if (!page.nextCursor || page.nextCursor === after) break
    after = page.nextCursor
  } while (items.length < page.total)

  return {
    items,
    total: page?.total ?? 0,
    summary: page?.summary ?? { actionable: 0, byReason: {}, byChangeType: {} },
  }
}
