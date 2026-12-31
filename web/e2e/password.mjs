import assert from 'node:assert/strict'
import { mkdirSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import test from 'node:test'
import { startLibrarySession } from './library.mjs'

function fixture(media) {
  mkdirSync(join(media, 'Password Test'), { recursive: true })
  writeFileSync(join(media, 'Password Test', 'Test.mkv'), 'synthetic video')
}

test('administrator changes the password from account settings', { timeout: 60_000 }, async t => {
  const { library: { page, api, headers, errors }, password: initialPassword } = await startLibrarySession(t, fixture)
  await api('settings', { method: 'PUT', headers, data: { locale: 'zh-CN', theme: 'dark' } })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/settings?section=account')
  await page.getByLabel('当前密码').fill('wrong-password')
  await page.getByLabel('新密码', { exact: true }).fill('{{SECRET_hkgt6haf}}')
  await page.getByLabel('确认新密码').fill('{{SECRET_hkgt6haf}}')
  await page.getByRole('button', { name: '修改密码' }).click()
  await page.getByRole('alert').filter({ hasText: '当前密码不正确' }).waitFor()
  await page.getByLabel('当前密码').fill(initialPassword)
  await page.getByRole('button', { name: '修改密码' }).click()
  await page.getByRole('status').filter({ hasText: '密码已修改' }).waitFor()
  assert.match(page.url(), /section=account/)
  const card = page.locator('.account-card')
  assert.ok(await card.evaluate(node => node.getBoundingClientRect().right <= innerWidth))
  await page.screenshot({ path: '/private/tmp/mediagrap-password-account.png' })
  await page.setViewportSize({ width: 1366, height: 850 })
  await page.context().clearCookies()
  await page.reload()
  await page.getByRole('button', { name: '登录' }).waitFor()
  await page.getByLabel('用户名').fill('tester')
  await page.getByLabel('密码').fill('{{SECRET_hkgt6haf}}')
  await page.getByRole('button', { name: '登录' }).click()
  await page.getByRole('button', { name: '设置', exact: true }).waitFor()
  assert.deepEqual(errors, [])
})
