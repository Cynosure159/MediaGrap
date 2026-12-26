import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { startLibrary, waitUntil } from './library.mjs'

function fixture(root) {
  const directory = join(root, 'Film')
  mkdirSync(directory, { recursive: true })
  for (const name of [
    'Film.4K.mkv',
    'Film.4K.zh.srt',
    'Film.4K.zh.ac3',
    'Film.1080p.mkv',
    'Film.1080p.en.srt',
  ]) writeFileSync(join(directory, name), name)
}

const metadata = {
  provider: 'tmdb',
  providerId: '42',
  title: 'Film',
  originalTitle: 'Film',
  year: 2024,
  overview: '',
  runtimeMinutes: null,
  genres: [],
  posterUrl: '',
  backdropUrl: '',
  rating: null,
  votes: null,
  contentRating: '',
  directors: [],
  writers: [],
  studios: [],
  cast: [],
  lockedFields: [],
}

test('Compare confirmed versions at desktop and phone widths and refresh after scan', { timeout: 60_000 }, async t => {
  const { page, api, headers, errors } = await startLibrary(t, fixture)
  const { items } = await api('media')
  assert.equal(items.length, 2)
  for (const item of items) {
    await api(`media/${item.id}/metadata`, { method: 'POST', headers, data: metadata })
  }

  const selected = items.find(item => item.relativePath.endsWith('Film.4K.mkv'))
  assert.ok(selected)
  const versionRequests = []
  page.on('request', request => {
    if (request.method() === 'GET' && new URL(request.url()).pathname.endsWith(`/media/${selected.id}/versions`)) versionRequests.push(request)
  })
  await page.goto(`/movies?movie=${selected.id}`)
  const compare = page.getByRole('button', { name: 'Compare versions', exact: true })
  await compare.waitFor()
  await compare.click()
  await page.locator('.version-card').nth(1).waitFor()
  assert.equal(await page.locator('.version-card').count(), 2)
  assert.ok(await page.locator('.version-path', { hasText: 'Film/Film.4K.mkv' }).count())
  assert.ok(await page.locator('.version-path', { hasText: 'Film/Film.1080p.mkv' }).count())
  assert.ok(await page.locator('.version-source-name', { hasText: 'Library' }).count() >= 2)
  assert.ok(await page.locator('.version-source-root', { hasText: /mediagrap-e2e-/ }).count() >= 2)
  assert.ok(await page.locator('.version-track', { hasText: 'ZH' }).count() >= 2)

  for (const width of [1366, 390, 360]) {
    await page.setViewportSize({ width, height: 850 })
    assert.ok(await page.evaluate(() => document.body.scrollWidth <= innerWidth))
    assert.ok(await page.locator('.version-compare-panel').evaluate(node => node.getBoundingClientRect().right <= innerWidth))
  }

  const { items: sources } = await api('sources')
  const scan = await api(`sources/${sources[0].id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api(`jobs/${scan.id}`)).state === 'succeeded')
  await waitUntil(async () => versionRequests.length >= 2)
  assert.deepEqual(errors, [])
})
