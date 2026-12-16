import assert from 'node:assert/strict'
import { acceptDebugConfirmations } from './debug-confirmations.mjs'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split('\n')
    .map((line) => line.split('=')),
)
const artifact = JSON.parse(await readFile(process.argv[3], 'utf8'))
const browser = await chromium.launch({ channel: 'chromium' })
const consolePage = await browser.newPage({ locale: 'en-US' })
const portal = await browser.newPage({ locale: 'en-US' })
const errors = []
acceptDebugConfirmations(portal, errors)
for (const page of [consolePage, portal]) {
  page.setDefaultTimeout(15000)
  page.on('pageerror', (error) => errors.push(error.message))
}

async function login(page, origin, email, password) {
  await page.goto(origin)
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.waitForURL((url) => url.origin === origin && !url.pathname.startsWith('/auth/'))
}

async function selectEndpoint(path) {
  await portal.locator('.arco-select[aria-label="API"]').click()
  await portal
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'GET ' + path })
    .click()
}

const submit = portal.getByRole('button', { name: 'Send request', exact: true })
const stream = portal.locator('.debug-response pre')
try {
  await login(consolePage, settings.CONSOLE_ORIGIN, artifact.admin_email, artifact.admin_password)
  await consolePage.goto(settings.CONSOLE_ORIGIN + '/#apis')
  await consolePage
    .getByRole('row')
    .filter({ hasText: 'NDJSON complete' })
    .getByRole('button', { name: 'Test API', exact: true })
    .click()
  await consolePage.getByLabel('Upstream NDJSON records (JSON array)', { exact: true }).fill(
    JSON.stringify([
      { type: 'entry', text: 'Browser record', private: 'hidden' },
      { type: 'done', text: 'complete' },
    ]),
  )
  const simulation = consolePage.waitForResponse((response) =>
    new URL(response.url()).pathname.endsWith('/apis/' + artifact.routes.complete.id + '/test'),
  )
  await consolePage.getByRole('button', { name: 'Run simulation', exact: true }).click()
  const simulated = await (await simulation).json()
  assert.deepEqual(simulated.response.data.records, [
    { kind: 'entry', message: 'Browser record' },
    { kind: 'done', message: 'complete' },
  ])

  await login(portal, settings.PORTAL_ORIGIN, artifact.developer_email, artifact.developer_password)
  const credential = await portal.evaluate(async (id) => {
    const response = await fetch('/auth/apps/' + id + '/credentials', {
      method: 'POST',
      body: '{}',
      headers: { 'Content-Type': 'application/json' },
    })
    if (!response.ok) throw new Error('Could not issue an application credential for the fixture')
    return response.json()
  }, artifact.app_id)
  const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
    method: 'POST',
    headers: {
      Authorization:
        'Basic ' + Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
    },
    body: new URLSearchParams({ grant_type: 'client_credentials' }),
  })
  assert.ok(tokenResponse.ok)
  const token = (await tokenResponse.json()).access_token
  await portal.goto(settings.PORTAL_ORIGIN + '/#debug')
  await selectEndpoint(artifact.routes.complete.path)
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(token)
  await submit.click()
  await stream.filter({ hasText: '"kind":"entry"' }).waitFor()
  await stream.filter({ hasText: '"kind":"done"' }).waitFor()
  assert.ok(!(await stream.textContent()).includes('private'))
  await selectEndpoint(artifact.routes.incomplete.path)
  await submit.click()
  await stream.filter({ hasText: 'STREAM_INCOMPLETE' }).waitFor()
  await portal
    .getByRole('alert')
    .filter({ hasText: 'The record stream ended with an error' })
    .waitFor()
  assert.deepEqual(errors, [])
  console.log(
    'PASS M14 Chromium NDJSON simulation, projected records, terminal record and protocol error',
  )
} finally {
  await browser.close()
}
