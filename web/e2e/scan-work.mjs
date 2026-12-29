import assert from 'node:assert/strict'
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { startLibrary, waitUntil } from './library.mjs'

function fixture(media) {
  mkdirSync(media, { recursive: true })
  writeFileSync(join(media, 'Seed.mkv'), 'synthetic seed')
}

test('scan review pages beyond 100 items and keeps missing details in Jobs', { timeout: 90_000 }, async t => {
  const { page, media, api, headers } = await startLibrary(t, fixture)
  const source = (await api('sources')).items[0]
  for (let index = 0; index < 101; index++) {
    writeFileSync(join(media, `Added-${String(index).padStart(3, '0')}.mkv`), `synthetic ${index}`)
  }

  const rescan = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api(`jobs/${rescan.id}`)).state === 'succeeded')
  await page.goto(`/jobs?scan=${rescan.id}&sourceId=${source.id}&changeType=added`)
  const pageOne = await api(`scan-work-items?scanId=${rescan.id}&sourceId=${source.id}&changeType=added&limit=50`)
  const pageTwo = await api(`scan-work-items?scanId=${rescan.id}&sourceId=${source.id}&changeType=added&limit=50&after=${pageOne.nextCursor}`)
  assert.deepEqual([pageOne.items.length, pageOne.total, pageOne.nextCursor], [50, 101, 50])
  assert.deepEqual([pageTwo.items.length, pageTwo.total, pageTwo.nextCursor], [50, 101, 100])
  await page.locator('.scan-work-row').nth(100).waitFor()
  assert.equal(await page.locator('.scan-work-row').count(), 101)
  await page.setViewportSize({ width: 390, height: 800 })
  assert.ok(await page.locator('.scan-work-panel').evaluate(node => node.getBoundingClientRect().right <= innerWidth))

  await page.locator('.scan-work-open').first().click()
  await page.waitForURL(/\/movies\?movie=\d+&todo=\d+/)

  rmSync(join(media, 'Added-000.mkv'))
  const missingScan = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api(`jobs/${missingScan.id}`)).state === 'succeeded')
  await page.goto(`/jobs?scan=${missingScan.id}&sourceId=${source.id}&changeType=missing`)
  await page.locator('.scan-work-row').first().waitFor()
  await page.locator('.scan-work-open').first().click()
  await page.waitForURL(new RegExp(`/jobs\\?scan=${missingScan.id}&sourceId=${source.id}&changeType=missing&work=\\d+`))
  await page.locator('.scan-work-missing-detail').waitFor()
  assert.match(await page.locator('.scan-work-missing-detail').textContent(), /Added-000\.mkv/)
})
