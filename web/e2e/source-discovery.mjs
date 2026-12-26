import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { startLibrary, waitUntil } from './library.mjs'

function fixture(root) {
  const season = join(root, 'Example Show', 'Season 01')
  mkdirSync(season, { recursive: true })
  writeFileSync(join(season, '01.mkv'), 'synthetic video')
}

function rootFixture(root) {
  mkdirSync(root, { recursive: true })
  writeFileSync(join(root, 'Root Show.S01E01.mkv'), 'synthetic video')
}

test('TV discovery keeps confirmed candidates reassignable and localizes examples', { timeout: 60_000 }, async t => {
  const { page, api, headers, errors } = await startLibrary(t, fixture)
  const { items: [source] } = await api('sources')

  await api(`sources/${source.id}/discovery`, {
    method: 'PUT',
    headers,
    data: { sourceType: 'tv', exclusionRules: [] },
  })
  const scan = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api('jobs/' + scan.id)).state === 'succeeded')

  const pending = await api(`sources/${source.id}/discovery`)
  assert.equal(pending.items.length, 1)
  assert.equal(pending.items[0].state, 'pending')
  await api(`sources/${source.id}/discovery/confirm`, {
    method: 'POST',
    headers,
    data: {
      mediaItemIds: [pending.items[0].mediaItemId],
      showPath: pending.items[0].showPath,
      showTitle: 'Example Show',
      seasonNumber: 1,
    },
  })

  await api('settings', { method: 'PUT', headers, data: { locale: 'zh-CN', theme: 'dark' } })
  await page.goto('/settings')
  const card = page.locator('.source-card', { hasText: source.name })
  await card.waitFor()
  const cardText = await card.textContent()
  assert.match(cardText, /剧集候选/)
  assert.doesNotMatch(cardText, /TV candidate/)

  const panel = page.locator('.discovery-panel')
  await panel.waitFor()
  assert.match(await panel.textContent(), /改归属/)
  assert.doesNotMatch(await panel.textContent(), /确认整季/)

  const request = page.waitForRequest(request =>
    request.method() === 'POST' && request.url().endsWith(`/sources/${source.id}/discovery/reassign`),
  )
  const response = page.waitForResponse(response =>
    response.request().method() === 'POST' && response.url().endsWith(`/sources/${source.id}/discovery/reassign`) && response.status() === 200,
  )
  await panel.locator('.discovery-title').fill('改名剧')
  await panel.getByRole('button', { name: '改归属', exact: true }).click()
  const reassign = await request
  const payload = reassign.postDataJSON()
  assert.deepEqual(payload.mediaItemIds, [pending.items[0].mediaItemId])
  assert.equal(payload.showTitle, '改名剧')
  await response
  assert.deepEqual(errors, [])
})

test('TV discovery preserves a root-level show path in the browser flow', { timeout: 60_000 }, async t => {
  const { page, api, headers, errors } = await startLibrary(t, rootFixture)
  const { items: [source] } = await api('sources')

  await api(`sources/${source.id}/discovery`, {
    method: 'PUT',
    headers,
    data: { sourceType: 'tv', exclusionRules: [] },
  })
  const scan = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api('jobs/' + scan.id)).state === 'succeeded')

  const discovery = await api(`sources/${source.id}/discovery`)
  assert.equal(discovery.items.length, 1)
  assert.equal(discovery.items[0].showPath, '.')
  await api(`sources/${source.id}/discovery/confirm`, {
    method: 'POST',
    headers,
    data: {
      mediaItemIds: [discovery.items[0].mediaItemId],
      showPath: '.',
      showTitle: 'Root Show',
      seasonNumber: 1,
    },
  })

  await api('settings', { method: 'PUT', headers, data: { locale: 'zh-CN', theme: 'dark' } })
  await page.goto('/settings')
  const card = page.locator('.source-card', { hasText: source.name })
  await card.waitFor()
  const panel = page.locator('.discovery-panel')
  await panel.waitFor()
  const request = page.waitForRequest(request =>
    request.method() === 'POST' && request.url().endsWith(`/sources/${source.id}/discovery/reassign`),
  )
  const response = page.waitForResponse(response =>
    response.request().method() === 'POST' && response.url().endsWith(`/sources/${source.id}/discovery/reassign`) && response.status() === 200,
  )
  await panel.locator('.discovery-title').fill('Renamed Root Show')
  await panel.getByRole('button', { name: '改归属', exact: true }).click()
  const reassign = await request
  const payload = reassign.postDataJSON()
  assert.deepEqual(payload.mediaItemIds, [discovery.items[0].mediaItemId])
  assert.equal(payload.showPath, '.')
  assert.equal(payload.showTitle, 'Renamed Root Show')
  await response
  assert.deepEqual(errors, [])
})
