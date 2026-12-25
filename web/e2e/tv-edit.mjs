import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, realpathSync, rmSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import test from 'node:test'
import { setTimeout as delay } from 'node:timers/promises'
import { chromium } from 'playwright'

function fixture(root) {
  for (const season of [1, 2]) {
    const dir = join(root, 'Fog', 'Season 0' + season)
    mkdirSync(dir, { recursive: true })
    writeFileSync(join(dir, 'season.nfo'), `<season><season>${season}</season><title>Volume ${season}</title><plot>Season plot</plot></season>`)
    for (const episode of [1, 2, 3]) {
      const path = join(dir, `Fog.S0${season}E0${episode}`)
      writeFileSync(path + '.mkv', 'synthetic video')
      writeFileSync(path + '.nfo', `<episodedetails><title>Episode ${episode}</title><season>${season}</season><episode>${episode}</episode><plot>Episode plot</plot><runtime>45</runtime><director>Lin</director><uniqueid type="tmdb">${season}0${episode}</uniqueid></episodedetails>`)
    }
  }
  writeFileSync(join(root, 'Fog', 'tvshow.nfo'), '<tvshow><title>雾中</title><originaltitle>Fog</originaltitle><plot>Old plot</plot><year>2024</year></tvshow>')
}

function contents(root) {
  return Object.fromEntries(readdirSync(root, { recursive: true, withFileTypes: true })
    .filter(entry => entry.isFile())
    .map(entry => {
      const path = join(entry.parentPath, entry.name)
      return [path, readFileSync(path, 'utf8')]
    }))
}

async function waitUntil(ready) {
  for (let attempt = 0; attempt < 100; attempt++) {
    if (await ready()) return
    await delay(100)
  }
  assert.fail('MediaGrap or scan did not become ready')
}

async function startServer(dir, media) {
  const port = createServer().listen(0, '127.0.0.1')
  await once(port, 'listening')
  const address = '127.0.0.1:' + port.address().port
  port.close()
  await once(port, 'close')
  const server = spawn(resolve('../bin/mediagrap'), [], {
    env: {
      MEDIAGRAP_MEDIA_ROOTS: media,
      MEDIAGRAP_CONFIG_DIR: join(dir, 'config'),
      MEDIAGRAP_CACHE_DIR: join(dir, 'cache'),
      MEDIAGRAP_FFPROBE_PATH: 'off',
      MEDIAGRAP_LISTEN: address,
    },
    stdio: ['ignore', 'ignore', 'inherit'],
  })
  await once(server, 'spawn')
  return { server, baseURL: 'http://' + address }
}

test('TV edits from the embedded inspector through SQLite and NFO', { timeout: 60_000 }, async t => {
  const dir = mkdtempSync(join(realpathSync(tmpdir()), 'mediagrap-tv-'))
  const media = join(dir, 'library')
  fixture(media)
  const files = contents(media)
  const { server, baseURL } = await startServer(dir, media)
  let browser
  t.after(async () => {
    await browser?.close()
    if (server.kill()) await once(server, 'exit')
    chmodSync(media, 0o700)
    rmSync(dir, { recursive: true })
  })
  await waitUntil(async () => (await fetch(baseURL + '/readyz').catch(() => null))?.ok)
  browser = await chromium.launch()
  const page = await browser.newPage({ baseURL, viewport: { width: 1366, height: 850 }, serviceWorkers: 'block' })
  page.setDefaultTimeout(6000)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  const api = async (path, options = {}) => {
    const result = await page.request.fetch('/api/v1/' + path, { failOnStatusCode: true, ...options })
    return result.json()
  }
  const { csrfToken } = await api('setup', { method: 'POST', data: { username: 'tester', password: crypto.randomUUID() } })
  const headers = { 'X-CSRF-Token': csrfToken }
  const source = await api('sources', { method: 'POST', headers, data: { name: 'Shows', rootPath: media } })
  const job = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api('jobs/' + job.id)).state === 'succeeded')
  const [show] = (await api('tv/shows')).items
  assert.equal(show.seasonCount, 2)
  const detail = () => api('tv/shows/' + show.id)
  const { episodes, metadata } = await detail()
  const episode = episodes.find(item => item.seasonNumber === 1 && item.episodeStart === 3)
  const showURL = '/shows?show=' + show.id
  const seasonURL = showURL + '&season=1'
  const episodeURL = seasonURL + '&episode=' + episode.id
  const button = name => page.getByRole('button', { name, exact: true })
  const title = page.locator('.edit-title-input')
  const plot = page.locator('.plot-textarea')
  const edit = async (name, summary, label = 'Edit') => {
    await button(label).click()
    await title.fill(name)
    await plot.fill(summary)
    assert.equal(await page.locator('.workshop-tabs button').count(), 5)
    assert.equal(await page.locator('.rail-nav-items button').count(), 4)
    assert.ok(await page.evaluate(() => document.body.scrollWidth <= innerWidth))
  }
  const saved = async (name, summary) => {
    await page.locator('h1.main-title', { hasText: name }).waitFor()
    await page.reload()
    await page.locator('h1.main-title', { hasText: name }).waitFor()
    assert.equal(await page.locator('.plot-paragraph').textContent(), summary)
  }

  await page.goto(showURL)
  await edit('雾中小镇', 'New & saved')
  await button('Save to library only').click()
  await saved('雾中小镇', 'New & saved')
  assert.deepEqual(contents(media), files)
  const afterShow = (await detail()).metadata
  assert.deepEqual(afterShow.episodes, metadata.episodes)
  assert.deepEqual(afterShow.seasons, metadata.seasons)
  assert.equal(afterShow.originalTitle, 'Fog')

  // Delay a real preview until another episode has been selected.
  await page.goto(episodeURL)
  await edit('Pending', 'Keep this draft')
  const previewPath = '**/api/v1/tv/shows/*/nfo-plans'
  const requested = Promise.withResolvers()
  const release = Promise.withResolvers()
  await page.route(previewPath, async route => {
    const response = await route.fetch()
    requested.resolve()
    await release.promise
    await route.fulfill({ response })
  }, { times: 1 })
  await button('Preview write').click()
  await requested.promise
  const selectEpisode = async code => {
    const row = page.locator('.episode-row', { hasText: code })
    const toggle = page.locator('.tree-chevron-btn').first()
    if (await toggle.getAttribute('aria-expanded') === 'false') await toggle.click()
    await row.click()
  }
  await selectEpisode('S01E02')
  release.resolve()
  await waitUntil(async () => await button('Preview write').isEnabled())
  assert.equal(await page.getByRole('dialog').count(), 0)
  assert.equal(await title.inputValue(), 'Episode 2')
  await selectEpisode('S01E03')
  await waitUntil(async () => await button('Preview write').isEnabled())
  assert.equal(await title.inputValue(), 'Pending')
  assert.equal(await plot.inputValue(), 'Keep this draft')
  await button('Cancel').click()
  assert.deepEqual((await detail()).metadata, afterShow)
  assert.deepEqual(contents(media), files)

  await page.setViewportSize({ width: 360, height: 800 })
  await page.goto(seasonURL)
  await edit('First winter', 'Season one')
  const actions = page.locator('.mobile-save-bar')
  assert.ok(await actions.evaluate(bar => bar.scrollWidth <= bar.clientWidth &&
    Array.from(bar.children).every(button => button.getBoundingClientRect().height >= 44)))
  await button('Save to library only').click()
  await saved('First winter', 'Season one')
  assert.deepEqual(contents(media), files)

  await api('settings', { method: 'PUT', headers, data: { locale: 'zh-CN', theme: 'dark' } })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto(episodeURL)
  await edit('第三集', 'Rock & roll', '编辑')
  const before = (await detail()).metadata
  const dialog = page.getByRole('dialog')
  await button('预览写入').click()
  await dialog.waitFor()
  assert.match(await dialog.textContent(), /S01E03/)
  assert.match(await dialog.locator('.target-path').textContent(), /Fog\.S01E03\.nfo$/)
  const xml = await dialog.locator('code').textContent()
  assert.match(xml, /Rock &amp; roll/)
  assert.match(xml, /<runtime>45<\/runtime>/)
  assert.match(xml, /<director>Lin<\/director><uniqueid type="tmdb">103<\/uniqueid>/)
  assert.ok(await dialog.evaluate(node => node.getBoundingClientRect().right <= innerWidth))
  await page.keyboard.press('Shift+Tab')
  assert.ok(await dialog.locator('.btn-primary').evaluate(node => node === document.activeElement))
  await page.keyboard.press('Tab')
  assert.ok(await dialog.locator('.close-btn').evaluate(node => node === document.activeElement))
  await dialog.getByRole('button', { name: '取消', exact: true }).click()
  assert.ok(await button('预览写入').evaluate(node => node === document.activeElement))
  assert.equal(await title.inputValue(), '第三集')
  assert.deepEqual((await detail()).metadata, before)
  assert.deepEqual(contents(media), files)

  await button('预览写入').click()
  await dialog.waitFor()
  await button('确认保存并写入 NFO').click()
  await saved('第三集', 'Rock & roll')
  files[join(media, 'Fog', 'Season 01', 'Fog.S01E03.nfo')] = xml
  assert.deepEqual(contents(media), files)
  const expected = before.episodes.find(ep => ep.seasonNumber === 1 && ep.episodeNumber === 3)
  Object.assign(expected, { title: '第三集', overview: 'Rock & roll' })
  assert.deepEqual((await detail()).metadata, before)

  if (process.getuid() !== 0) {
    await edit('Keep me', 'Pending', '编辑')
    await button('预览写入').click()
    await dialog.waitFor()
    chmodSync(media, 0o555)
    await button('确认保存并写入 NFO').click()
    await page.locator('.inspector-error').waitFor()
    assert.equal(await title.inputValue(), 'Keep me')
    assert.equal(await plot.inputValue(), 'Pending')
    assert.deepEqual((await detail()).metadata, before)
    await page.reload()
    await edit('Read-only', 'Saved locally', '编辑')
    assert.equal(await button('预览写入').isDisabled(), true)
    await button('仅保存到库').click()
    await saved('Read-only', 'Saved locally')
    assert.deepEqual(contents(media), files)
  }
  assert.deepEqual(errors, [])
})
