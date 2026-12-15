import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

if (!process.argv[2]) throw new Error('Usage: pnpm test:browser <isolated acceptance settings.env>')
const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
assert.equal(settings.UPSTREAM_NAMES, 'fixture', 'Use an isolated acceptance stack')
for (const name of ['CONSOLE_ORIGIN', 'PORTAL_ORIGIN', 'AUTH_ISSUER']) {
  assert.equal(new URL(settings[name]).hostname, '127.0.0.1')
}
const initialPasswords = [...readFileSync(0, 'utf8').matchAll(/^\s*Initial password[ \t]+([A-Za-z0-9_-]{24})\s*$/gm)]
assert.equal(initialPasswords.length, 1, 'Expected one administrator password in console output')
const initialPassword = initialPasswords[0][1]
const consoleOrigin = settings.CONSOLE_ORIGIN
const portalOrigin = settings.PORTAL_ORIGIN
const operator = 'admin@sonaops.local'
const developer = 'browser-developer@fixture.invalid'
const password = randomBytes(24).toString('base64url')
const browser = await chromium.launch({ channel: 'chromium' })
const admin = await browser.newPage({ viewport: { width: 1360, height: 900 } })
const portal = await browser.newPage({ viewport: { width: 1200, height: 830 }, acceptDownloads: true })
admin.setDefaultTimeout(10_000)
portal.setDefaultTimeout(10_000)
const errors = []
const progress = []
for (const page of [admin, portal]) {
  page.on('response', response => {
    const url = new URL(response.url())
    if (url.pathname.startsWith('/assets/')) return
    progress.push([response.request().method(), url.pathname, response.status()].join(' '))
  })
}
for (const page of [admin, portal]) page.on('pageerror', (error) => errors.push(error.message))

function locator(page, role, name) {
  return page.getByRole(role, { name, exact: true })
}

async function button(page, name) {
  await locator(page, 'button', name).first().click()
}

async function link(page, name) {
  await locator(page, 'link', name).first().click()
}

async function login(page, email, secret = password) {
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(secret)
  await button(page, 'Sign in')
  await locator(page, 'heading', 'Overview').waitFor()
}

async function row(page, name) {
  const value = page.getByRole('row').filter({ hasText: name }).first()
  await value.waitFor()
  return value
}

async function submit(page, path, label, status = 200) {
  const response = page.waitForResponse(
    (res) =>
      new URL(res.url()).pathname === path &&
      ['POST', 'PATCH', 'DELETE', 'PUT'].includes(res.request().method()),
  )
  await button(page, label)
  const completed = await response
  assert.equal(completed.status(), status, path + ' returned unexpected status')
  return completed
}

async function requestField(page, index, from, to, type) {
  await button(page, 'Add request field')
  await page.getByLabel('Request field source').nth(index).fill(from)
  await page.getByLabel('Request field destination').nth(index).fill(to)
  await page.locator('.map-row').nth(index).getByLabel('Type').selectOption(type)
  await page.locator('.map-row').nth(index).getByLabel('Required').check()
}

try {
  await admin.goto(consoleOrigin)
  await portal.goto(portalOrigin)
  await locator(portal, 'link', 'Sign in to Developer Portal').waitFor()
  await link(admin, 'Sign in to Admin Console')
  await admin.getByLabel('Email', { exact: true }).fill(operator)
  await admin.getByLabel('Password', { exact: true }).fill(initialPassword)
  await button(admin, 'Sign in')
  await locator(admin, 'heading', 'Change initial password').waitFor()
  await admin.getByLabel('Initial password', { exact: true }).fill(initialPassword)
  await admin.getByLabel('New password (14–72 bytes)', { exact: true }).fill(password)
  await admin.getByLabel('Confirm new password', { exact: true }).fill(password)
  await button(admin, 'Change password and sign in')
  await locator(admin, 'heading', 'Overview').waitFor()
  await link(admin, 'APIs')
  await admin.getByText('No APIs configured', { exact: true }).waitFor()

  await link(admin, 'API groups')
  await button(admin, 'New group')
  await admin.getByLabel('Name', { exact: true }).fill('Browser Protocol')
  await submit(admin, '/manage/admin/groups', 'Save', 201)
  await row(admin, 'Browser Protocol')
  await link(admin, 'Upstreams')
  await button(admin, 'Register upstream')
  await admin.getByLabel('Upstream name').fill('Browser Fixture')
  await admin.getByLabel('Deployment target').selectOption('fixture')
  await submit(admin, '/manage/admin/upstreams', 'Register', 201)
  await row(admin, 'Browser Fixture')

  await link(admin, 'APIs')
  await button(admin, 'New API')
  await admin.getByLabel('API Name').fill('Browser Echo')
  await admin.getByLabel('API group').selectOption({ label: 'Browser Protocol' })
  await admin.getByLabel('Public method').selectOption('POST')
  await admin.getByLabel('Public path').fill('/openapi/v1/browser/{segment}')
  await admin.getByLabel('Upstream', { exact: true }).selectOption({ label: 'Browser Fixture' })
  await admin.getByLabel('Upstream method').selectOption('POST')
  await admin.getByLabel('Upstream path').fill('/protocol/{segment}')
  await requestField(admin, 0, 'path.segment', 'path.segment', 'string')
  await requestField(admin, 1, 'query.in', 'query.out', 'string')
  await requestField(admin, 2, 'body.input', 'body.value', 'integer')
  await button(admin, 'Add response field')
  await admin.getByLabel('Response field source').fill('result.value')
  await admin.getByLabel('Response field destination').fill('value')
  const created = await (await submit(admin, '/manage/admin/apis', 'Save draft', 201)).json()
  await row(admin, 'Browser Echo')

  await link(admin, 'Publish release')
  await button(admin, 'Publish release')
  await admin.getByLabel('Notes').fill('Browser acceptance release')
  await locator(admin.getByRole('dialog'), 'button', 'Publish release').click()
  await row(admin, 'Browser acceptance release')

  await link(admin, 'Developers')
  await button(admin, 'Invite developer')
  await admin.getByLabel('Name', { exact: true }).fill('Browser Developer')
  await admin.getByLabel('Email', { exact: true }).fill(developer)
  await submit(admin, '/manage/admin/developers', 'Generate invitation', 201)
  const inviteDialog = admin.getByRole('dialog')
  await inviteDialog.getByText('Shown only once.', { exact: false }).waitFor()
  const invitation = (await inviteDialog.locator('code').textContent()).trim()
  await locator(inviteDialog, 'button', 'Close').click()

  await button(portal, 'I have an invitation')
  await portal.getByLabel('Invitation token').fill(invitation)
  await portal.getByLabel('Password', { exact: true }).fill(password)
  await button(portal, 'Activate account')
  await login(portal, developer)
  await link(portal, 'My Applications')
  await portal.getByText('No applications yet', { exact: true }).waitFor()
  await button(portal, 'Create application')
  await portal.getByLabel('Application name').fill('Browser Application')
  const app = await (await submit(portal, '/manage/portal/applications', 'Save application', 201)).json()
  await row(portal, 'Browser Application')
  await button(portal, 'Application credentials')
  const credential = await (
    await submit(portal, '/auth/apps/' + app.id + '/credentials', 'Generate credential', 201)
  ).json()
  await portal.getByText(credential.app_secret, { exact: true }).waitFor()
  await button(portal, 'Hide saved secret')
  await portal.getByText(credential.app_secret, { exact: true }).waitFor({ state: 'detached' })
  await locator(portal.getByRole('dialog'), 'button', 'Close').click()

  await link(portal, 'API documentation')
  await row(portal, 'Browser Echo')
  await button(portal, 'View documentation')
  const download = portal.waitForEvent('download')
  await link(portal.getByRole('dialog'), 'Download OpenAPI')
  const file = await download
  const specification = JSON.parse(await readFile(await file.path(), 'utf8'))
  assert.ok(specification.paths['/openapi/v1/browser/{segment}'].post)
  await locator(portal.getByRole('dialog'), 'button', 'Request access').click()
  await portal.getByLabel('Application', { exact: true }).selectOption({ label: 'Browser Application' })
  await submit(portal, '/manage/portal/permissions', 'Submit request', 201)
  await link(admin, 'Access requests')
  assert.match(await (await row(admin, 'Browser Application')).innerText(), /Pending/)
  await button(admin, 'Grant')
  await submit(admin, '/manage/admin/permissions', 'Confirm')
  await (await row(admin, 'Browser Application')).getByText('Granted', { exact: true }).waitFor()

  const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
    method: 'POST',
    headers: {
      Authorization:
        'Basic ' + Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
    },
    body: new URLSearchParams({ grant_type: 'client_credentials' }),
  })
  assert.equal(tokenResponse.status, 200)
  const token = (await tokenResponse.json()).access_token
  await button(portal, 'Debug')
  assert.equal(await portal.getByLabel('API', { exact: true }).inputValue(), created.id)
  await portal.getByLabel('Bearer token').fill(token)
  await portal.getByLabel('Path parameter segment').fill('browser')
  await portal.getByLabel('Query parameters').fill('in=portal')
  await portal.getByLabel('JSON body').fill('{"input": 12}')
  await submit(portal, '/openapi/v1/browser/browser', 'Send request')
  await portal.getByText('HTTP 200', { exact: true }).waitFor()
  const envelope = JSON.parse(await portal.locator('.debug-response pre').textContent())
  assert.deepEqual(envelope.data, { value: 12 })
  assert.ok(envelope.request_id)

  await button(admin, 'Revoke')
  await submit(admin, '/manage/admin/permissions', 'Confirm')
  await submit(portal, '/openapi/v1/browser/browser', 'Send request', 403)
  await portal.getByText('HTTP 403', { exact: true }).waitFor()
  await button(portal, 'Clear token')
  assert.equal(await portal.getByLabel('Bearer token').inputValue(), '')
  await link(portal, 'Access history')
  await (await row(portal, 'Browser Echo')).getByText('Revoked', { exact: true }).waitFor()
  await portal.setViewportSize({ width: 390, height: 844 })
  await button(portal, 'Open navigation')
  await link(portal, 'Getting started')
  await locator(portal, 'heading', 'Getting started').waitFor()
  await link(admin, 'Settings')
  const updatedOperator = 'new-operator@fixture.invalid'
  const updatedPassword = randomBytes(24).toString('base64url')
  await admin.getByLabel('Sign-in email', { exact: true }).fill(updatedOperator)
  await admin.getByLabel('Current password', { exact: true }).fill(password)
  await admin.getByLabel('New password (optional)', { exact: true }).fill(updatedPassword)
  await admin.getByLabel('Confirm new password', { exact: true }).fill(updatedPassword)
  await submit(admin, '/auth/account', 'Save account', 204)
  await login(admin, updatedOperator, updatedPassword)
  assert.deepEqual(errors, [])
  console.log(
    'PASS Chromium browser console and portal: automatic admin, initial password change, later account edit, publish, invitation, credentials, approval and mobile navigation',
  )
} catch (error) {
  console.error(progress.slice(-16).join('\n'))
  throw error
} finally {
  await browser.close()
}
