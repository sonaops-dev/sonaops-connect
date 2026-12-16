import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const index = line.indexOf('=')
      return [line.slice(0, index), line.slice(index + 1)]
    }),
)
const origin = settings.CONSOLE_ORIGIN
if (new URL(origin).hostname !== '127.0.0.1') throw new Error('Expected isolated loopback origin')
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US' })
page.setDefaultTimeout(10000)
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
const auth = [
  { id: 'auth-a', name: 'Basic A', kind: 'basic', enabled: true },
  { id: 'auth-b', name: 'Basic B', kind: 'basic', enabled: true },
]
const inbound = [
  { id: 'webhook-a', name: 'Incoming A', key: 'incoming-a', enabled: true, versions: [] },
  { id: 'webhook-b', name: 'Incoming B', key: 'incoming-b', enabled: true, versions: [] },
]
let releaseAuth
let notifyAuth
const authStarted = new Promise((resolve) => {
  notifyAuth = resolve
})
const authHeld = new Promise((resolve) => {
  releaseAuth = resolve
})
await page.route('**/manage/**', async (route) => {
  const request = route.request()
  const path = new URL(request.url()).pathname
  if (path === '/manage/session')
    return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
  if (path === '/manage/admin/upstreams') return route.fulfill({ json: [upstream] })
  if (path === '/manage/admin/gateway-status') return route.fulfill({ json: { instances: [] } })
  if (path.endsWith('/auth-profiles') && request.method() === 'GET')
    return route.fulfill({ json: auth })
  if (path.endsWith('/webhook-profiles') && request.method() === 'GET')
    return route.fulfill({ json: inbound })
  if (path.endsWith('/auth-profiles/auth-a/credentials')) {
    notifyAuth()
    await authHeld
    return route.fulfill({ status: 500, json: { message: 'Stage failed' } })
  }
  if (path.endsWith('/webhook-profiles/webhook-a/credentials'))
    return route.fulfill({ status: 500, json: { message: 'Stage failed' } })
  throw new Error(`Unexpected request ${request.method()} ${path}`)
})
function unloadBlocked() {
  return page.evaluate(() => {
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    return event.defaultPrevented
  })
}
try {
  await page.goto(origin + '/#upstreams')
  await page
    .getByRole('row')
    .filter({ hasText: upstream.name })
    .getByRole('button', { name: 'Manage', exact: true })
    .click()
  await page.getByRole('button', { name: 'Authentication credentials', exact: true }).click()
  let modal = page.getByRole('dialog', { name: 'Authentication credentials', exact: true })
  await modal.getByLabel('Credential profile', { exact: true }).click()
  await page.locator('.arco-select-option:visible').filter({ hasText: 'Basic A' }).click()
  await modal.getByLabel('username', { exact: true }).fill('user')
  await modal.getByLabel('password', { exact: true }).fill('secret-a')
  assert.equal(await unloadBlocked(), true)
  await modal.getByLabel('Credential profile', { exact: true }).click()
  page.once('dialog', (dialog) => dialog.dismiss())
  await page.locator('.arco-select-option:visible').filter({ hasText: 'Basic B' }).click()
  assert.equal(await modal.getByLabel('password', { exact: true }).inputValue(), 'secret-a')
  page.once('dialog', (dialog) => dialog.dismiss())
  await modal.getByRole('button', { name: 'Close', exact: true }).click()
  assert.equal(await modal.getByLabel('password', { exact: true }).inputValue(), 'secret-a')
  await modal.getByRole('button', { name: 'Stage credential version', exact: true }).click()
  await authStarted
  assert.equal(await modal.getByLabel('password', { exact: true }).isDisabled(), true)
  await page.evaluate(() => {
    location.hash = '#groups'
  })
  await page.waitForURL('**/#upstreams')
  assert.equal(await unloadBlocked(), true)
  releaseAuth()
  await modal.getByText('Stage failed', { exact: true }).waitFor()
  await modal
    .getByText('The credential inputs were cleared after submission. Re-enter them to retry.', {
      exact: true,
    })
    .waitFor()
  assert.equal(await modal.getByLabel('password', { exact: true }).inputValue(), '')
  await modal.getByLabel('password', { exact: true }).fill('retry-secret')
  page.once('dialog', (dialog) => dialog.accept())
  await modal.getByRole('button', { name: 'Close', exact: true }).click()
  await modal.waitFor({ state: 'hidden' })
  await page.getByRole('button', { name: 'Inbound webhook profiles', exact: true }).click()
  modal = page.getByRole('dialog', { name: 'Inbound webhook profiles', exact: true })
  const a = modal
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: /Incoming A/ }) })
    .last()
  const b = modal
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: /Incoming B/ }) })
    .last()
  await a.getByRole('button', { name: 'Stage credential', exact: true }).click()
  await a.getByLabel('Credential (whsec_…)', { exact: true }).fill('whsec_example')
  page.once('dialog', (dialog) => dialog.dismiss())
  await b.getByRole('button', { name: 'Stage credential', exact: true }).click()
  assert.equal(
    await a.getByLabel('Credential (whsec_…)', { exact: true }).inputValue(),
    'whsec_example',
  )
  assert.equal(await unloadBlocked(), true)
  await a.getByRole('button', { name: 'Stage credential', exact: true }).click()
  await modal.getByText('Stage failed', { exact: true }).waitFor()
  await modal
    .getByText('The credential inputs were cleared after submission. Re-enter them to retry.', {
      exact: true,
    })
    .waitFor()
  assert.equal(await a.getByLabel('Credential (whsec_…)', { exact: true }).inputValue(), '')
  await a.getByLabel('Credential (whsec_…)', { exact: true }).fill('whsec_retry')
  page.once('dialog', (dialog) => dialog.accept())
  await modal.getByRole('button', { name: 'Close', exact: true }).click()
  await modal.waitFor({ state: 'hidden' })
  assert.equal(await unloadBlocked(), false)
  console.log('PASS upstream profile input and request protection')
} finally {
  releaseAuth()
  await browser.close()
}
