import assert from 'node:assert/strict'
import { chmodSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import test from 'node:test'
import { startLibrary } from './library.mjs'

const original = '<movie><title>North</title><plot>On the river</plot></movie>'

function fixture(media) {
  const dir = join(media, 'North')
  mkdirSync(dir, { recursive: true })
  writeFileSync(join(dir, 'North.2024.mkv'), 'synthetic video')
  writeFileSync(join(dir, 'movie.nfo'), original)
}

test('Movie raw XML, preview, cancellation, external edit and file-only retry', { timeout: 60_000 }, async t => {
  const { page, media, api, errors } = await startLibrary(t, fixture)
  const { items: [film] } = await api('media')
  const target = join(media, 'North', 'movie.nfo')
  const url = '/movies?movie=' + film.id
  const detail = async () => (await api('media/' + film.id)).metadata
  const before = await detail()
  const button = name => page.getByRole('button', { name, exact: true })
  const dialog = page.getByRole('dialog')
  const disk = () => readFileSync(target, 'utf8')
  await page.goto(url + '&tab=nfo')
  await page.locator('.file-tag', { hasText: 'North/movie.nfo' }).waitFor()
  assert.equal(await page.locator('.xml-code code').textContent(), original)

  await button('Overview').click()
  await button('Edit').click()
  await page.locator('.plot-textarea').fill('River & sea')
  await button('Preview write').click()
  await dialog.waitFor()
  const proposed = await dialog.locator('code').textContent()
  assert.match(proposed, /River &amp; sea/)
  assert.match(await dialog.locator('.target-path').textContent(), /North\/movie\.nfo$/)
  await button('On disk').click()
  assert.equal(await dialog.locator('code').textContent(), original)
  await button('Changes').click()
  assert.match(await dialog.locator('del').textContent(), /On the river/)
  assert.match(await dialog.locator('ins').textContent(), /River &amp; sea/)
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(disk(), original)
  assert.deepEqual(await detail(), before)

  await page.setViewportSize({ width: 360, height: 800 })
  await button('Preview write').click()
  await dialog.waitFor()
  assert.ok(await dialog.evaluate(node => node.getBoundingClientRect().right <= innerWidth))
  const changed = original.replace('river', 'shore')
  writeFileSync(target, changed)
  await button('Save and write NFO').click()
  await page.locator('.inspector-error', { hasText: 'Preview expired' }).waitFor()
  assert.equal(await page.locator('.plot-textarea').inputValue(), 'River & sea')
  assert.deepEqual(await detail(), before)
  assert.equal(disk(), changed)

  await button('Preview write').click()
  await dialog.waitFor()
  assert.equal(await dialog.locator('code').textContent(), proposed)
  const writes = []
  page.on('request', request => {
    if (request.method() === 'POST') writes.push(new URL(request.url()).pathname)
  })
  const checkRetry = process.getuid() !== 0
  if (checkRetry) chmodSync(dirname(target), 0o555)
  try {
    await button('Save and write NFO').click()
    if (checkRetry) {
      await button('Retry file only').waitFor()
      await page.getByRole('button', { name: /Back to list/ }).click()
      await page.locator('.media-row .title-primary', { hasText: 'North' }).waitFor()
      await page.locator('.write-status code', { hasText: 'North/movie.nfo' }).waitFor()
      assert.ok(await button('Retry file only').evaluate(node => node.getBoundingClientRect().right <= innerWidth))
      assert.equal((await detail()).overview, 'River & sea')
      assert.equal(disk(), changed)
    }
  } finally {
    if (checkRetry) chmodSync(dirname(target), 0o700)
  }
  if (checkRetry) await button('Retry file only').click()
  await page.locator('.write-status[role=status]', { hasText: 'NFO written' }).waitFor()
  await page.locator('.write-status summary').click()
  await page.locator('.write-status code', { hasText: 'North/movie.nfo' }).waitFor()
  assert.equal(await page.locator('.write-status li button').count(), 0)
  assert.equal(writes.length, checkRetry ? 2 : 1)
  assert.match(writes[0], /^\/api\/v1\/write-plans\/[^/]+\/apply$/)
  if (checkRetry) assert.equal(writes[0], writes[1])
  assert.equal(disk(), proposed)
  await page.goto(url + '&tab=nfo')
  await page.locator('.xml-code code', { hasText: 'River &amp; sea' }).waitFor()
  assert.equal(await page.locator('.xml-code code').textContent(), proposed)
  assert.equal((await detail()).overview, 'River & sea')
  assert.deepEqual(errors, [])
})
