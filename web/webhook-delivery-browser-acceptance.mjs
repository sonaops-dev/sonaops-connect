import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split('\n')
    .map((line) => line.split('=')),
)
const user = JSON.parse(await readFile(process.argv[3], 'utf8'))
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1440, height: 1000 } })
const errors = []
page.on('pageerror', (error) => errors.push(error.message))
page.setDefaultTimeout(15_000)

try {
  await page.goto(settings.CONSOLE_ORIGIN)
  await page.getByLabel('Email', { exact: true }).fill(user.email)
  await page.getByLabel('Password', { exact: true }).fill(user.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.waitForURL(
    (url) => url.origin === settings.CONSOLE_ORIGIN && !url.pathname.startsWith('/auth/'),
  )
  await page.goto(settings.CONSOLE_ORIGIN + '/#webhook-delivery')
  await page.getByRole('button', { name: 'Add destination', exact: true }).click()
  const target = page.getByRole('dialog', { name: 'Add destination', exact: true })
  await target.getByLabel('Destination key', { exact: true }).fill('browser-restricted')
  await target
    .getByLabel('Destination HTTPS URL', { exact: true })
    .fill('https://restricted-webhook.fixture.test/browser')
  await target.getByRole('button', { name: 'Add destination', exact: true }).click()
  const credential = page.getByRole('dialog', { name: 'Webhook signing secret', exact: true })
  const secret = credential.getByLabel('Webhook signing secret', { exact: true })
  assert.equal(await secret.getAttribute('type'), 'password')
  await credential.getByRole('button', { name: 'Close', exact: true }).click()
  await secret.waitFor({ state: 'detached' })
  await page.getByLabel('Event ID', { exact: true }).fill('browser-event')
  await page.getByLabel('Event JSON', { exact: true }).fill('{"fixture": true}')
  await page.getByRole('button', { name: 'Queue event', exact: true }).click()
  await page.getByRole('status').filter({ hasText: 'Event queued.' }).waitFor()
  const row = page.getByRole('row').filter({ hasText: /Pending|Sending|Failed/ })
  await row.getByRole('button', { name: 'Attempts', exact: true }).click()
  await page
    .getByRole('dialog', { name: 'Attempts', exact: true })
    .getByRole('button', { name: 'Close', exact: true })
    .click()
  assert.deepEqual(errors, [])
  console.log(
    'PASS D04 Chromium target creation, masked one-time credential, enqueue and attempt view',
  )
} finally {
  await browser.close()
}
