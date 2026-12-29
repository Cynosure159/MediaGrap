import assert from 'node:assert/strict'
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { startLibrary, waitUntil } from './library.mjs'

const season = 'Dawn/Season 01/'
const pattern = season + 'New.S${seasonNumberPad}E${episodeNumberPad}'
const episodes = {
  'Old.S01E01E02.mkv': 'first two episodes',
  'Old.S01E01E02.zh-Hans.srt': 'subtitles',
  'Old.S01E01E02.ass': 'captions',
  'Old.S01E01E02.nfo': '<episodedetails><title>Sunrise</title><season>1</season><episode>1</episode></episodedetails>',
  'Old.S01E04.mkv': 'fourth episode',
}

function fixture(root) {
  mkdirSync(join(root, season), { recursive: true })
  for (const [name, content] of Object.entries(episodes)) writeFileSync(join(root, season, name), content)
  mkdirSync(join(root, 'Before'))
  for (const name of ['North.mkv', 'South.mp4', 'South.en.srt', 'poster.jpg', 'Taken.mkv']) writeFileSync(join(root, 'Before', name), name)
}

function planner(page) {
  const button = name => page.getByRole('button', { name, exact: true })
  const input = page.locator('.pattern-input')
  const rows = page.locator('.rename-plan-card .rename-row')
  const confirm = button('Confirm rename and move')
  const preview = async value => {
    await input.fill(value)
    await button('Preview rename').click()
    await rows.first().waitFor()
  }
  const applies = []
  page.on('request', request => {
    if (request.method() === 'POST' && request.url().endsWith('/apply')) applies.push(request.url())
  })
  return { input, rows, confirm, preview, applies }
}

test('Preview all episode files, preserve multi-episode coverage and IDs across a scan', { timeout: 60_000 }, async t => {
  const { page, media, api, headers, errors } = await startLibrary(t, fixture)
  const { items: [show] } = await api('tv/shows')
  const detail = () => api('tv/shows/' + show.id)
  const before = (await detail()).episodes
  const ranges = items => items.map(ep => [ep.seasonNumber, ep.episodeStart, ep.episodeEnd])
  assert.deepEqual(ranges(before), [[1, 1, 2], [1, 4, 4]])
  const url = '/shows?show=' + show.id + '&tab=files'
  const { input, rows, confirm, preview, applies } = planner(page)
  await page.goto(url + '&season=1&episode=' + before[0].id)
  await page.locator('.scope-pill', { hasText: 'S01E01–E02' }).waitFor()
  await preview(pattern)
  await page.locator('.plan-warning', { hasText: 'more than one possible owner' }).waitFor()
  assert.equal(await rows.count(), 4)
  assert.equal(await confirm.count(), 0)

  await page.goto(url + '&season=1')
  await page.locator('.scope-pill', { hasText: 'Season 1 · Video files 2' }).waitFor()
  await preview(pattern)
  assert.equal(await rows.count(), 5)
  const paths = await rows.locator('.current-path').allTextContents()
  assert.ok(paths.some(path => path.endsWith('.zh-Hans.srt')))
  assert.ok(paths.some(path => path.endsWith('.ass')))
  assert.ok(paths.some(path => path.endsWith('.nfo')))
  await confirm.waitFor()
  await input.fill(season + 'No episode numbers')
  assert.equal(await rows.count(), 0)
  assert.equal(await confirm.count(), 0)
  await preview(season + 'No episode numbers')
  await page.locator('.plan-warning', { hasText: 'Keep the original season and episode range' }).waitFor()
  assert.equal(await confirm.count(), 0)
  await page.goto(url + '&season=1')
  await preview(pattern)
  assert.equal(await rows.count(), 5)
  await confirm.waitFor()
  await page.goto(url)
  await preview(pattern)
  await page.locator('.scope-pill', { hasText: 'Whole show · Video files 2' }).waitFor()
  await confirm.scrollIntoViewIfNeeded()
  const sourceLink = await page.locator('.source-download').boundingBox()
  const button = await confirm.boundingBox()
  assert.ok(button.y + button.height <= sourceLink.y)
  const names = Object.keys(episodes)
  const targets = names.map(name => name.replace('Old', 'New'))
  assert.equal(await rows.count(), names.length)
  for (const [i, name] of names.entries()) {
    const row = rows.filter({ has: page.locator('.current-path', { hasText: season + name }) })
    assert.equal(await row.locator('.planned-path').textContent(), season + targets[i])
  }
  const folder = join(media, season)
  assert.deepEqual(readdirSync(folder).sort(), names.sort())
  for (const width of [390, 360]) {
    await page.setViewportSize({ width, height: 800 })
    await confirm.scrollIntoViewIfNeeded()
    await confirm.click({ trial: true })
    const rect = await confirm.boundingBox()
    const actions = await page.locator('.action-bar-right').boundingBox()
    const nav = await page.locator('.nav-rail').boundingBox()
    assert.ok(rect.y + rect.height <= nav.y && rect.height >= 44)
    assert.ok(rect.x >= 0 && rect.x + rect.width <= width && rect.width >= actions.width - 1)
    assert.ok(await page.evaluate(() => document.body.scrollWidth <= innerWidth))
  }
  await confirm.click()
  await page.locator('.result-info', { hasText: 'Succeeded' }).waitFor()
  assert.deepEqual(await rows.locator('.file-result').allTextContents(), targets.map(() => 'Done'))
  assert.equal(applies.length, 1)
  assert.equal(await confirm.count(), 0)
  assert.deepEqual(readdirSync(folder).sort(), targets.sort())
  for (const [name, content] of Object.entries(episodes)) {
    assert.equal(readFileSync(join(folder, name.replace('Old', 'New')), 'utf8'), content)
  }
  const scan = await api('sources/' + show.sourceId + '/scans', { method: 'POST', headers })
  await waitUntil(async () => (await api('jobs/' + scan.id)).state === 'succeeded')
  const after = (await detail()).episodes
  assert.deepEqual(ranges(after), ranges(before))
  assert.deepEqual(after.map(ep => ep.id), before.map(ep => ep.id))
  assert.deepEqual(after.map(ep => ep.relativePath), before.map(ep => ep.relativePath.replace('Old', 'New')))
  assert.deepEqual(errors, [])
})

test('Movie folder previews list their contents and reject stale selections and files', { timeout: 60_000 }, async t => {
  const { page, media, api, errors } = await startLibrary(t, fixture)
  const { items } = await api('media')
  const north = items.find(film => film.relativePath === 'Before/North.mkv')
  const south = items.find(film => film.relativePath === 'Before/South.mp4')
  const { input, rows, confirm, preview, applies } = planner(page)
  await page.goto('/movies?movie=' + north.id + '&tab=files')
  await preview('Before/Taken')
  await page.locator('.plan-warning', { hasText: 'A target path already exists' }).waitFor()
  assert.equal(await confirm.count(), 0)
  await preview('After/New')
  const carried = rows.filter({ has: page.locator('.operation-tag--move_with_dir') })
  for (const name of ['South.mp4', 'South.en.srt', 'poster.jpg']) {
    const row = carried.filter({ has: page.locator('.current-path', { hasText: 'Before/' + name }) })
    assert.equal(await row.locator('.planned-path').textContent(), 'After/' + name)
  }
  const requested = Promise.withResolvers()
  const deliver = Promise.withResolvers()
  const path = '**/api/v1/media/' + north.id + '/rename-plans'
  await page.route(path, async route => {
    const response = await route.fetch()
    requested.resolve(response.status())
    await deliver.promise
    await route.fulfill({ response })
  }, { times: 1 })
  await input.fill('Before/Late')
  await input.press('Enter')
  assert.equal(await requested.promise, 201)
  await page.locator('.media-row .title-primary', { hasText: 'South' }).click()
  await page.waitForURL(url => url.searchParams.get('movie') === String(south.id))
  const received = page.waitForResponse(path)
  deliver.resolve()
  await (await received).finished()
  if (!await input.isVisible()) await page.getByRole('button', { name: 'File audit', exact: true }).click()
  await input.waitFor()
  assert.equal(await rows.count(), 0)
  assert.equal(await confirm.count(), 0)
  assert.deepEqual(applies, [])
  assert.deepEqual(readdirSync(media).sort(), ['Before', 'Dawn'])
  assert.equal(readFileSync(join(media, 'Before', 'North.mkv'), 'utf8'), 'North.mkv')

  await preview('Before/River')
  const folder = join(media, 'Before')
  const names = readdirSync(folder).sort()
  const subtitle = join(folder, 'South.en.srt')
  writeFileSync(subtitle, 'Edited after preview')
  // Let the server enqueue the real job, then lose only its response to the browser.
  const accepted = Promise.withResolvers()
  await page.route('**/rename-plans/*/apply', async route => {
    const response = await route.fetch()
    accepted.resolve(await response.json())
    await route.abort('failed')
  }, { times: 1 })
  await confirm.click()
  const job = await accepted.promise
  await page.locator('.result-info', { hasText: 'Confirmation uncertain' }).waitFor()
  assert.equal(await confirm.count(), 0)
  await waitUntil(async () => (await api('jobs/' + job.id)).state === 'failed')
  await page.locator('.result-info').getByRole('button', { name: 'Refresh', exact: true }).click()
  await page.locator('.plan-warning', { hasText: 'Source files changed' }).waitFor()
  assert.equal(await rows.filter({ hasText: 'South.en.srt' }).locator('.file-result').textContent(), 'Failed')
  assert.equal(await rows.filter({ hasText: 'South.mp4' }).locator('.file-result').textContent(), 'Skipped')
  assert.equal(await confirm.count(), 0)
  assert.equal(applies.length, 1)
  assert.deepEqual(readdirSync(folder).sort(), names)
  assert.equal(readFileSync(subtitle, 'utf8'), 'Edited after preview')
  assert.deepEqual(errors, [])
})


test('Cancelling a queued rename finishes its plan without replaying files', { timeout: 60_000 }, async t => {
  const { page, media, api, headers, errors } = await startLibrary(t, fixture)
  const { items } = await api('media')
  const north = items.find(film => film.relativePath === 'Before/North.mkv')
  const { rows, confirm, preview, applies } = planner(page)
  await page.goto('/movies?movie=' + north.id + '&tab=files')
  let planId = ''
  await page.route('**/api/v1/media/' + north.id + '/rename-plans', async route => {
    const response = await route.fetch()
    const data = await response.json()
    planId = data.id
    await route.fulfill({ response, body: JSON.stringify(data) })
  }, { times: 1 })
  await preview('After/Cancelled')
  const accepted = Promise.withResolvers()
  await page.route('**/rename-plans/*/apply', async route => {
    const response = await route.fetch()
    const job = await response.json()
    accepted.resolve(job)
    const cancelled = await api('jobs/' + job.id + '/cancel', { method: 'POST', headers })
    assert.equal(cancelled.state, 'cancelled')
    await route.fulfill({ response })
  }, { times: 1 })
  await confirm.click()
  const job = await accepted.promise
  await page.locator('.result-info', { hasText: 'Cancelled' }).waitFor()
  await waitUntil(async () => (await api('jobs/' + job.id)).state === 'cancelled')
  assert.ok((await rows.locator('.file-result').allTextContents()).every(status => status === 'Skipped'))
  assert.equal(await confirm.count(), 0)
  const plan = await api('rename-plans/' + planId)
  assert.equal(plan.state, 'cancelled')
  const replay = await page.request.fetch('/api/v1/rename-plans/' + planId + '/apply', { method: 'POST', headers })
  assert.equal(replay.status(), 409)
  assert.deepEqual(readdirSync(join(media, 'Before')).sort(), ['North.mkv', 'South.en.srt', 'South.mp4', 'Taken.mkv', 'poster.jpg'])
  assert.deepEqual(applies, [new URL('/api/v1/rename-plans/' + planId + '/apply', page.url()).href])
  assert.deepEqual(errors, [])
})
