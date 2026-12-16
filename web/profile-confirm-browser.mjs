import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
const origin = settings.CONSOLE_ORIGIN
if (new URL(origin).hostname !== '127.0.0.1') throw new Error('Expected isolated loopback origin')
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US' })
const upstream = {
  id: 'upstream-id',
  name: 'Example upstream',
  identifier: 'example',
  description: '',
  scheme: 'https',
  host: 'example.invalid',
  port: 443,
  allow_cidrs: [],
  timeout_ms: 0,
  health_path: '',
  breaker_failures: 0,
  breaker_cooldown_ms: 0,
  enabled: true,
  authentication: { type: 'none' },
  caller_identity: { type: 'none' },
  published: false,
}
const profile = {
  id: 'profile-id',
  key: 'webhook-key',
  name: 'Incoming events',
  enabled: true,
  versions: [{ id: 'version-id', state: 'pending' }],
}
const mutations = []
await page.route('**/manage/**', async (route) => {
  const request = route.request()
  const path = new URL(request.url()).pathname
  let data
  if (path === '/manage/session') data = { role: 'admin', email: 'admin@example.test' }
  else if (path === '/manage/admin/upstreams') data = [upstream]
  else if (path === '/manage/admin/gateway-status') data = { instances: [] }
  else if (
    path === '/manage/admin/upstreams/upstream-id/webhook-profiles' &&
    request.method() === 'GET'
  )
    data = [profile]
  else if (path.startsWith('/manage/admin/upstreams/upstream-id/webhook-profiles/')) {
    mutations.push({ method: request.method(), path, body: request.postDataJSON() })
    data = {}
  } else throw new Error(`Unexpected request ${request.method()} ${path}`)
  await route.fulfill({ json: data })
})
try {
  await page.goto(origin + '/#upstreams')
  await page
    .getByRole('row')
    .filter({ hasText: 'Example upstream' })
    .getByRole('button', { name: 'Manage', exact: true })
    .click()
  await page.getByRole('button', { name: 'Inbound webhook profiles', exact: true }).click()
  const profiles = page.getByRole('dialog', { name: 'Inbound webhook profiles', exact: true })
  for (const [buttonName, title, expectedPath] of [
    ['Disable profile', 'Disable profile', '/profile-id'],
    ['Activate', 'Activate', '/profile-id/credentials/version-id/activate'],
    ['Revoke', 'Revoke', '/profile-id/credentials/version-id/revoke'],
  ]) {
    const before = mutations.length
    await profiles.getByRole('button', { name: buttonName, exact: true }).click()
    const confirm = page.getByRole('dialog', { name: title, exact: true })
    await confirm.getByText('Incoming events', { exact: false }).waitFor()
    await confirm.getByText('profile-id', { exact: true }).waitFor()
    if (buttonName !== 'Disable profile')
      await confirm.getByText('version-id', { exact: true }).waitFor()
    await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(mutations.length, before)
    await profiles.getByRole('button', { name: buttonName, exact: true }).click()
    await confirm.getByRole('button', { name: title, exact: true }).click()
    await confirm.waitFor({ state: 'hidden' })
    assert.equal(mutations.length, before + 1)
    assert.ok(mutations.at(-1).path.endsWith(expectedPath))
    if (buttonName === 'Activate') assert.deepEqual(mutations.at(-1).body, { overlap_seconds: 300 })
  }
  console.log('PASS inbound webhook profile confirmations and cancellation')
} finally {
  await browser.close()
}
