import assert from 'node:assert/strict'
import { acceptDebugConfirmations } from './debug-confirmations.mjs'
import { readFile } from 'node:fs/promises'
import { createHash } from 'node:crypto'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split('\n')
    .map((line) => line.split('=')),
)
const artifact = JSON.parse(await readFile(process.argv[3], 'utf8'))
const pdf = Buffer.from('%PDF-1.7\nsonaops-file\x00\xff\n%%EOF\n', 'latin1')
const expected = {
  content_type: 'application/pdf',
  bytes: pdf.length,
  sha256: 'sha256:' + createHash('sha256').update(pdf).digest('hex'),
}
const browser = await chromium.launch({ channel: 'chromium' })
const admin = await browser.newPage({ locale: 'en-US', viewport: { width: 1440, height: 1000 } })
const portal = await browser.newPage({ locale: 'en-US', acceptDownloads: true })
const errors = []
acceptDebugConfirmations(portal, errors)
for (const page of [admin, portal]) {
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
try {
  await login(admin, settings.CONSOLE_ORIGIN, artifact.admin_email, artifact.admin_password)
  await admin.goto(settings.CONSOLE_ORIGIN + '/#apis')
  let row = admin.getByRole('row').filter({ hasText: 'Opaque inspect' })
  await row.getByRole('button', { name: 'Edit', exact: true }).click()
  await admin
    .getByRole('navigation', { name: 'API editor sections' })
    .getByText('Request configuration', { exact: true })
    .click()
  assert.equal(
    await admin.getByLabel('Public request Body format', { exact: true }).inputValue(),
    'raw',
  )
  assert.equal(
    await admin.getByLabel('Upstream request Body format', { exact: true }).inputValue(),
    'raw',
  )
  assert.ok(
    (await admin.getByLabel('Allowed media types (one per line)').first().inputValue()).includes(
      'multipart/form-data',
    ),
  )
  await admin.getByLabel('Public request Body format', { exact: true }).selectOption('none')
  await admin
    .getByRole('dialog', { name: 'Change format?', exact: true })
    .getByRole('button', { name: 'Change format', exact: true })
    .click()
  await admin.getByLabel('Public request Body format', { exact: true }).selectOption('raw')
  await admin
    .getByRole('dialog', { name: 'Change format?', exact: true })
    .getByRole('button', { name: 'Change format', exact: true })
    .click()
  assert.equal(
    await admin.getByLabel('Upstream request Body format', { exact: true }).inputValue(),
    'raw',
  )
  for (const editor of await admin.getByLabel('Allowed media types (one per line)').all()) {
    if (await editor.isVisible()) {
      await editor.fill('application/pdf\nmultipart/form-data\napplication/x-www-form-urlencoded')
      await editor.blur()
    }
  }
  const saved = admin.waitForResponse(
    (response) =>
      response.request().method() === 'PUT' &&
      new URL(response.url()).pathname.endsWith('/apis/' + artifact.routes.inspect.id),
  )
  await admin.getByRole('button', { name: 'Save draft', exact: true }).click()
  const edited = await (await saved).json()
  assert.equal(edited.public_request.format, 'raw')
  assert.ok(edited.upstream_request.raw.media_types.includes('multipart/form-data'))
  row = admin.getByRole('row').filter({ hasText: 'Opaque inspect' })
  await row.getByRole('button', { name: 'Test API', exact: true }).click()
  await admin
    .getByLabel('Choose body file', { exact: true })
    .setInputFiles({ name: 'report.pdf', mimeType: 'application/pdf', buffer: pdf })
  await admin
    .getByLabel('Upstream fixture (JSON)', { exact: true })
    .fill(JSON.stringify({ ...expected, private: 'hidden' }))
  let result = admin.waitForResponse(
    (response) =>
      response.request().method() === 'POST' && new URL(response.url()).pathname.endsWith('/test'),
  )
  await admin.getByRole('button', { name: 'Run simulation', exact: true }).click()
  let value = await (await result).json()
  assert.deepEqual(value.response.data, expected)
  assert.equal(value.upstream_request.raw.sha256, expected.sha256)
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Invoke the registered upstream' })
    .click()
  await admin
    .getByRole('checkbox', { name: /Confirm the configured upstream/ })
    .locator('xpath=ancestor::label[1]')
    .click()
  result = admin.waitForResponse(
    (response) =>
      response.request().method() === 'POST' && new URL(response.url()).pathname.endsWith('/test'),
  )
  await admin.getByRole('button', { name: 'Send live request', exact: true }).click()
  value = await (await result).json()
  assert.deepEqual(value.response.data, expected)
  await login(portal, settings.PORTAL_ORIGIN, artifact.developer_email, artifact.developer_password)
  const credential = await portal.evaluate(
    async (apiIDs) => {
      const send = async (path, body) => {
        const response = await fetch(path, {
          method: 'POST',
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        })
        if (!response.ok) throw new Error('Browser fixture setup returned ' + response.status)
        return response.json()
      }
      const app = await send('/manage/portal/applications', {
        name: 'Opaque browser client ' + Date.now(),
        description: '',
        ip_allowlist: [],
        api_ids: apiIDs,
      })
      return send('/auth/apps/' + app.id + '/credentials', {})
    },
    [artifact.routes.inspect.id, artifact.routes.download.id],
  )
  const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
    method: 'POST',
    headers: {
      Authorization:
        'Basic ' + Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
      'Content-Type': 'application/x-www-form-urlencoded',
    },
    body: new URLSearchParams({ grant_type: 'client_credentials' }),
  })
  assert.ok(tokenResponse.ok)
  artifact.token = (await tokenResponse.json()).access_token
  await portal.goto(settings.PORTAL_ORIGIN + '/#debug')
  await portal.locator('.arco-select[aria-label="API"]').click()
  await portal
    .locator('.arco-select-option:visible')
    .filter({ hasText: artifact.routes.download.path })
    .click()
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(artifact.token)
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  const link = portal.getByRole('link', { name: /Download received file/ })
  await link.waitFor()
  const download = portal.waitForEvent('download')
  await link.click()
  const file = await download
  assert.equal(file.suggestedFilename(), 'report.pdf')
  assert.deepEqual(await readFile(await file.path()), pdf)
  await portal.locator('.arco-select[aria-label="API"]').click()
  await portal
    .locator('.arco-select-option:visible')
    .filter({ hasText: artifact.routes.inspect.path })
    .click()
  await portal.getByText('Body', { exact: true }).click()
  await portal
    .getByLabel('Choose body file', { exact: true })
    .setInputFiles({ name: 'report.pdf', mimeType: 'application/pdf', buffer: pdf })
  result = portal.waitForResponse(
    (response) =>
      response.request().method() === 'POST' &&
      new URL(response.url()).pathname === artifact.routes.inspect.path,
  )
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  assert.deepEqual((await (await result).json()).data, expected)
  assert.deepEqual(errors, [])
  console.log(
    'PASS M9 Chromium raw editors, bounded file simulation/live tests, portal upload and byte-exact PDF download',
  )
} finally {
  await browser.close()
}
