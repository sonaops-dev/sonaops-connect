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
if (!origin || new URL(origin).hostname !== '127.0.0.1')
  throw new Error('Expected loopback console origin')
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US' })
const client = {
  id: 'client-1',
  client_id: 'client-id',
  name: 'Example',
  description: '',
  enabled: true,
  allow_rest: true,
  allow_mcp: false,
  scopes: ['apis:read'],
  allowed_cidrs: [],
  requests_per_minute: 600,
}
let releaseIssue
let issuedCount = 0
const issuing = new Promise((resolve) => {
  releaseIssue = resolve
})
await page.route('**/manage/**', async (route) => {
  const request = route.request()
  const path = new URL(request.url()).pathname
  let data
  if (path === '/manage/session') data = { role: 'admin', email: 'admin@example.test' }
  else if (path === '/manage/admin/management-clients') data = [client]
  else if (path === '/manage/admin/management-scopes') data = ['apis:read']
  else if (path === '/manage/admin/management-endpoints') data = { origin: 'https://example.test' }
  else if (path === '/manage/admin/management-clients/client-1/credentials') {
    if (request.method() === 'POST') {
      issuedCount++
      await issuing
      data = {
        client_id: 'client-id',
        client_secret: 'one-time-secret',
        expires_at: '2030-01-01T00:00:00Z',
      }
    } else data = []
  } else throw new Error(`Unexpected request ${request.method()} ${path}`)
  await route.fulfill({ json: data })
})
try {
  await page.goto(origin + '/#management-clients')
  await page.getByRole('button', { name: 'Edit', exact: true }).click()
  let dialog = page.getByRole('dialog', { name: 'Edit management application' })
  await dialog.getByLabel('Name', { exact: true }).fill('Changed')
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    true,
  )
  page.once('dialog', (prompt) => prompt.dismiss())
  await page.evaluate(() => {
    location.hash = '#overview'
  })
  await page.waitForURL('**/#management-clients')
  assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Changed')
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Changed')
  page.once('dialog', (prompt) => prompt.accept())
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  await page.getByRole('button', { name: 'Credentials', exact: true }).click()
  dialog = page.getByRole('dialog', { name: 'Credentials for Example' })
  await dialog.getByRole('button', { name: 'Issue credential', exact: true }).click()
  await page.waitForTimeout(100)
  assert.equal(issuedCount, 1)
  await page.keyboard.press('Escape')
  assert.equal(await dialog.isVisible(), true)
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    true,
  )
  await page.evaluate(() => {
    location.hash = '#overview'
  })
  await page.waitForURL('**/#management-clients')
  releaseIssue()
  await dialog.getByLabel('Client secret', { exact: true }).waitFor()
  await page.waitForFunction(() =>
    [...document.querySelectorAll('button')].some(
      (button) => button.textContent?.trim() === 'Issue credential' && !button.disabled,
    ),
  )
  assert.equal(
    await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
    'one-time-secret',
  )
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    true,
  )
  await dialog.focus()
  const escapeHandled = new Promise((resolve, reject) => {
    page.once('dialog', (prompt) => prompt.dismiss().then(resolve, reject))
  })
  await page.keyboard.press('Escape')
  await escapeHandled
  assert.equal(
    await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
    'one-time-secret',
  )
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Issue credential', exact: true }).click()
  assert.equal(issuedCount, 1)
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Close', exact: true }).click()
  assert.equal(
    await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
    'one-time-secret',
  )
  page.once('dialog', (prompt) => prompt.dismiss())
  await page.evaluate(() => {
    location.hash = '#overview'
  })
  await page.waitForURL('**/#management-clients')
  assert.equal(
    await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
    'one-time-secret',
  )
  page.once('dialog', (prompt) => prompt.accept())
  await dialog.getByRole('button', { name: 'Close', exact: true }).click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    false,
  )
  console.log('PASS management application draft and one-time secret guards')
} finally {
  releaseIssue()
  await browser.close()
}
