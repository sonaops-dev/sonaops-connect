import assert from 'node:assert/strict'
import { acceptDebugConfirmations } from './debug-confirmations.mjs'
import { readFile } from 'node:fs/promises'
import { randomBytes } from 'node:crypto'
import { chromium } from 'playwright'
const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split('\n')
    .map((line) => line.split('=')),
)
const artifact = JSON.parse(await readFile(process.argv[3], 'utf8'))
const browser = await chromium.launch({ channel: 'chromium' })
const admin = await browser.newPage({ locale: 'en-US', viewport: { width: 1440, height: 1000 } })
const portal = await browser.newPage({
  locale: 'en-US',
  acceptDownloads: true,
  viewport: { width: 1440, height: 1000 },
})
const errors = []
acceptDebugConfirmations(portal, errors)
for (const page of [admin, portal]) {
  page.setDefaultTimeout(15000)
  page.on('pageerror', (err) => errors.push(err.message))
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
  await admin.getByRole('button', { name: 'Async task template', exact: true }).click()
  const modal = admin.getByRole('dialog', { name: 'Async task template', exact: true })
  const suffix = randomBytes(4).toString('hex')
  await modal.getByLabel('Name', { exact: true }).fill('Browser tasks ' + suffix)
  admin.once('dialog', (dialog) => dialog.dismiss())
  await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(
    await modal.getByLabel('Name', { exact: true }).inputValue(),
    'Browser tasks ' + suffix,
  )
  await modal.getByLabel('Task family key', { exact: true }).fill('browser.tasks.' + suffix)
  await modal.getByLabel('API group', { exact: true }).selectOption(artifact.group_id)
  await modal.getByLabel('Published upstream', { exact: true }).selectOption(artifact.upstream_id)
  await modal
    .getByLabel('Public task base path', { exact: true })
    .fill('/api/browser-jobs-' + suffix)
  await modal.getByRole('button', { name: 'Preview changes', exact: true }).click()
  await modal.getByText('POST /api/browser-jobs-' + suffix, { exact: true }).waitFor()
  admin.once('dialog', (dialog) => dialog.dismiss())
  await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
  await modal.getByText('POST /api/browser-jobs-' + suffix, { exact: true }).waitFor()
  const created = admin.waitForResponse(
    (r) => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/task-templates'),
  )
  await modal.getByRole('button', { name: 'Create draft APIs', exact: true }).click()
  const rows = await (await created).json()
  assert.equal(rows.length, 6)
  assert.equal(new Set(rows.map((r) => r.task.role)).size, 6)
  assert.ok(rows.every((row) => row.task.version === 'v1' && row.task.result_mode === 'resource'))
  await modal.waitFor({ state: 'hidden' })
  await admin.getByRole('button', { name: 'Async task template', exact: true }).click()
  await modal.getByLabel('Name', { exact: true }).fill('Minimal browser tasks ' + suffix)
  await modal.getByLabel('Task family key', { exact: true }).fill('minimal.tasks.' + suffix)
  await modal.getByLabel('API group', { exact: true }).selectOption(artifact.group_id)
  await modal.getByLabel('Published upstream', { exact: true }).selectOption(artifact.upstream_id)
  await modal
    .getByLabel('Public task base path', { exact: true })
    .fill('/api/minimal-jobs-' + suffix)
  await modal.getByLabel('Task version', { exact: true }).fill('v2')
  await modal.getByLabel('Task result', { exact: true }).selectOption('none')
  await modal.getByLabel('Include recovery by original idempotency key').uncheck()
  await modal.getByLabel('Include cancellation').uncheck()
  await modal.getByLabel('Include SSE progress and completion').uncheck()
  const plannedMinimal = admin.waitForResponse(
    (r) =>
      r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/task-templates/plan'),
  )
  await modal.getByRole('button', { name: 'Preview changes', exact: true }).click()
  const minimal = await (await plannedMinimal).json()
  assert.deepEqual(minimal.apis.map((row) => row.task.role).sort(), ['status', 'submit'])
  assert.ok(
    minimal.apis.every((row) => row.task.version === 'v2' && row.task.result_mode === 'none'),
  )
  await modal.getByText('POST /api/minimal-jobs-' + suffix, { exact: true }).waitFor()
  admin.once('dialog', (dialog) => dialog.accept())
  await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
  await modal.waitFor({ state: 'hidden' })
  await login(portal, settings.PORTAL_ORIGIN, artifact.developer_email, artifact.developer_password)
  async function applicationToken(apiIDs, name) {
    const credential = await portal.evaluate(
      async ({ apiIDs, name }) => {
        const send = async (path, body) => {
          const r = await fetch(path, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body),
          })
          if (!r.ok) throw new Error('Fixture setup ' + r.status)
          return r.json()
        }
        const app = await send('/manage/portal/applications', {
          name,
          description: '',
          ip_allowlist: [],
          api_ids: apiIDs,
        })
        return send('/auth/apps/' + app.id + '/credentials', {})
      },
      { apiIDs, name },
    )
    const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
      method: 'POST',
      headers: {
        Authorization:
          'Basic ' +
          Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
        'Content-Type': 'application/x-www-form-urlencoded',
      },
      body: new URLSearchParams({ grant_type: 'client_credentials' }),
    })
    assert.ok(tokenResponse.ok)
    return (await tokenResponse.json()).access_token
  }
  const token = await applicationToken(
    Object.values(artifact.routes).map((route) => route.id),
    'Task browser ' + suffix,
  )
  const statusToken = await applicationToken(
    [artifact.routes.status.id],
    'Task status only ' + suffix,
  )
  await portal.goto(settings.PORTAL_ORIGIN + '/#catalog')
  await portal.getByText('Task lifecycle', { exact: true }).waitFor()
  await portal.goto(settings.PORTAL_ORIGIN + '/#debug')
  await portal.locator('.arco-select[aria-label="API"]').click()
  await portal
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'POST ' + artifact.routes.submit.path })
    .click()
  await portal.getByLabel('Idempotency-Key', { exact: true }).fill('browser-task-' + suffix)
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(token)
  await portal.getByText('Body', { exact: true }).click()
  await portal.getByLabel('JSON body', { exact: true }).fill('{"input":"normal"}')
  const submitted = portal.waitForResponse(
    (r) =>
      r.request().method() === 'POST' && new URL(r.url()).pathname === artifact.routes.submit.path,
  )
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  const response = await submitted
  assert.equal(response.status(), 202)
  const task = (await response.json()).data
  assert.equal(response.headers()['location'], artifact.routes.submit.path + '/' + task.task_id)
  await portal.getByRole('button', { name: 'status', exact: true }).click()
  await portal.getByText('Parameters', { exact: true }).click()
  assert.equal(
    await portal.getByLabel('Path parameter id', { exact: true }).inputValue(),
    task.task_id,
  )
  await new Promise((resolve) => setTimeout(resolve, 1700))
  const status = portal.waitForResponse(
    (r) => r.request().method() === 'GET' && new URL(r.url()).pathname.endsWith('/' + task.task_id),
  )
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  assert.equal((await (await status).json()).data.state, 'succeeded')
  await portal.getByRole('button', { name: 'result', exact: true }).click()
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  const link = portal.getByRole('link', { name: /Download received file/ })
  await link.waitFor()
  const downloading = portal.waitForEvent('download')
  await link.click()
  const downloaded = await downloading
  assert.deepEqual(
    await readFile(await downloaded.path()),
    Buffer.from('%PDF-1.7\nsonaops-file\x00\xff\n%%EOF\n', 'latin1'),
  )
  await portal.getByRole('button', { name: 'cancel', exact: true }).click()
  await portal.getByText('Parameters', { exact: true }).click()
  const cancelID = portal.getByLabel('Path parameter id', { exact: true })
  const cancelPath = artifact.routes.cancel.path.replace('{id}', task.task_id)
  let cancellationRequests = 0
  const countCancellation = (request) => {
    if (request.method() === 'DELETE' && new URL(request.url()).pathname.startsWith('/api/'))
      cancellationRequests++
  }
  portal.on('request', countCancellation)
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  let confirmCancellation = portal.getByRole('dialog', { name: 'Cancel this task?', exact: true })
  await confirmCancellation.getByText(cancelPath, { exact: true }).waitFor()
  await cancelID.evaluate((input) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(
      input,
      'changed-task',
    )
    input.dispatchEvent(new Event('input', { bubbles: true }))
    document.querySelector('[role="dialog"][aria-label="Cancel this task?"] form').requestSubmit()
  })
  await confirmCancellation.waitFor({ state: 'hidden' })
  assert.equal(cancellationRequests, 0)
  await cancelID.fill(task.task_id)
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  confirmCancellation = portal.getByRole('dialog', { name: 'Cancel this task?', exact: true })
  await confirmCancellation.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(cancellationRequests, 0)
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  confirmCancellation = portal.getByRole('dialog', { name: 'Cancel this task?', exact: true })
  const cancelled = portal.waitForResponse(
    (r) => r.request().method() === 'DELETE' && new URL(r.url()).pathname === cancelPath,
  )
  await confirmCancellation
    .getByRole('button', { name: 'Send cancellation request', exact: true })
    .click()
  await cancelled
  assert.equal(cancellationRequests, 1)
  portal.off('request', countCancellation)
  await portal.locator('.arco-select[aria-label="API"]').click()
  await portal
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'POST ' + artifact.routes.submit.path })
    .click()
  const originalKey = 'browser-recovery-' + suffix
  await portal.getByLabel('Idempotency-Key', { exact: true }).fill(originalKey)
  await portal.getByText('Body', { exact: true }).click()
  await portal.getByLabel('JSON body', { exact: true }).fill('{"input":"unknown"}')
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  await portal.getByText('HTTP 504', { exact: true }).waitFor()
  await portal
    .getByText(
      'The submission outcome is unknown. Use lookup with the original key before submitting again.',
      { exact: true },
    )
    .waitFor()
  assert.equal(await portal.getByRole('button', { name: 'status', exact: true }).count(), 0)
  await portal.getByRole('button', { name: 'lookup', exact: true }).click()
  await portal.getByText('Parameters', { exact: true }).click()
  const keyInput = portal.getByLabel('Path parameter key', { exact: true })
  assert.equal(await keyInput.getAttribute('type'), 'password')
  assert.ok(
    (await keyInput.inputValue()) === originalKey,
    'Lookup is prefilled with the original key',
  )
  const recovered = portal.waitForResponse(
    (r) =>
      r.request().method() === 'GET' &&
      new URL(r.url()).pathname === artifact.routes.lookup.path.replace('{key}', originalKey),
  )
  await portal.getByRole('button', { name: 'Send request', exact: true }).click()
  assert.ok((await (await recovered).json()).data.task_id)
  await portal.getByRole('button', { name: 'status', exact: true }).click()
  assert.ok(await portal.getByLabel('Path parameter id', { exact: true }).inputValue())
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(statusToken)
  await portal.getByText('Parameters', { exact: true }).click()
  assert.equal(await portal.getByLabel('Path parameter id', { exact: true }).inputValue(), '')
  await portal.getByRole('button', { name: 'lookup', exact: true }).waitFor({ state: 'hidden' })
  await portal.getByRole('button', { name: 'result', exact: true }).waitFor({ state: 'hidden' })
  await admin.goto(settings.CONSOLE_ORIGIN + '/#logs')
  await admin.getByLabel('API ID', { exact: true }).fill(artifact.routes.submit.id)
  await admin.getByLabel('HTTP status', { exact: true }).fill('504')
  await admin.getByRole('button', { name: 'Search', exact: true }).click()
  const unknown = admin.getByRole('row').filter({ hasText: artifact.unknown_request_id })
  await unknown.getByText('Write outcome unknown', { exact: true }).waitFor()
  await unknown
    .getByRole('button', {
      name: `View details: request ${artifact.unknown_request_id}`,
      exact: true,
    })
    .click()
  await admin.getByText('Termination reason', { exact: true }).waitFor()
  await admin.getByText('OUTCOME_UNKNOWN', { exact: true }).last().waitFor()
  assert.deepEqual(errors, [])
  console.log(
    'PASS M12 Chromium task templates, polling, PDF download, original-key recovery, application switch, and unknown-write audit details',
  )
} finally {
  await browser.close()
}
