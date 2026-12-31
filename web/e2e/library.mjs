import assert from 'node:assert/strict'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { chmodSync, mkdtempSync, readFileSync, realpathSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'
import { chromium } from 'playwright'

export async function waitUntil(ready) {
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

export async function startLibrary(t, fixture) {
  return (await startLibrarySession(t, fixture)).library
}

export async function startLibrarySession(t, fixture) {
  const dir = mkdtempSync(join(realpathSync(tmpdir()), 'mediagrap-e2e-'))
  const media = join(dir, 'library')
  fixture(media)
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
  const { bootstrapRequired } = await api('setup/status')
  assert.equal(bootstrapRequired, true)
  const bootstrapToken = readFileSync(join(dir, 'config', 'setup-token'), 'utf8').trim()
  const password = crypto.randomUUID()
  const { csrfToken } = await api('setup', {
    method: 'POST',
    data: { username: 'tester', password, bootstrapToken },
  })
  const headers = { 'X-CSRF-Token': csrfToken }
  const source = await api('sources', { method: 'POST', headers, data: { name: 'Library', rootPath: media } })
  const job = await api(`sources/${source.id}/scans`, { method: 'POST', headers })
  await waitUntil(async () => (await api('jobs/' + job.id)).state === 'succeeded')
  return { library: { page, media, api, headers, errors }, password }
}
