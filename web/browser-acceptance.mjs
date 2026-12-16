import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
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
assert.match(settings.FIXTURE_IP, /^10\.201\.\d+\.26$/, 'Use an isolated acceptance fixture')
assert.match(settings.FIXTURE_SECONDARY_IP, /^10\.201\.\d+\.27$/, 'Use an isolated secondary fixture')
assert.ok(settings.FIXTURE_KEYS_DIR, 'Use an isolated fixture key directory')
for (const name of ['CONSOLE_ORIGIN', 'PORTAL_ORIGIN', 'AUTH_ISSUER']) {
  assert.equal(new URL(settings[name]).hostname, '127.0.0.1')
}
const initialPassword = (await readFile(join(process.env.CONFIG_DIR, 'secrets/admin_password'), 'utf8')).trimEnd()
assert.match(initialPassword, /^[0-9a-f]{24}$/, 'Expected a generated administrator password')
const consoleOrigin = settings.CONSOLE_ORIGIN
const portalOrigin = settings.PORTAL_ORIGIN
const operator = 'admin@sonaops.local'
const developer = 'browser-developer@fixture.invalid'
const browser = await chromium.launch({ channel: 'chromium' })
const adminContext = await browser.newContext({ locale: 'en-US', viewport: { width: 1360, height: 900 }, acceptDownloads: true })
const admin = await adminContext.newPage()
const portal = await browser.newPage({ locale: 'en-US', viewport: { width: 1200, height: 830 }, acceptDownloads: true })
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

async function setArcoCheckbox(checkbox, checked = true) {
  if (await checkbox.isChecked() !== checked) await checkbox.locator('..').click()
  assert.equal(await checkbox.isChecked(), checked)
}

async function login(page, email, secret) {
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(secret)
  await button(page, 'Sign in')
  await locator(page, 'heading', 'Overview').waitFor()
}

async function completeInitialLogin(page, email, temporaryPassword, nextPassword) {
  await page.getByLabel('Email', { exact: true }).fill(email)
  await page.getByLabel('Password', { exact: true }).fill(temporaryPassword)
  await button(page, 'Sign in')
  await locator(page, 'heading', 'Create your password').waitFor()
  assert.equal(await page.locator('[name="password"]').count(), 0)
  await page.getByLabel('New password', { exact: true }).fill('1234567')
  await button(page, 'Save and sign in')
  await page.getByRole('alert').getByText('Use at least 8 characters.', { exact: true }).waitFor()
  await page.getByLabel('New password', { exact: true }).fill(nextPassword)
  await button(page, 'Show password')
  assert.equal(await page.getByLabel('New password', { exact: true }).getAttribute('type'), 'text')
  await button(page, 'Hide password')
  await button(page, 'Save and sign in')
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

async function declareRequest(section, title, query, bodyField) {
  await locator(section, 'button', 'Add path parameter').click()
  const pathName = section.getByLabel(title + ' Path name', { exact: true })
  await pathName.fill('')
  await pathName.pressSequentially('segment')
  await pathName.blur()
  await locator(section, 'button', 'Add path parameter').click()
  const duplicateName = section.getByLabel(title + ' Path name', { exact: true }).nth(1)
  await duplicateName.fill('segment')
  await duplicateName.blur()
  assert.equal(await duplicateName.inputValue(), 'parameter1')
  await duplicateName.locator('xpath=ancestor::tr[1]').getByRole('button', { name: 'Remove parameter' }).click()
  await locator(section, 'button', 'Add query parameter').click()
  await section.getByLabel(title + ' Query name', { exact: true }).fill(query)
  await setArcoCheckbox(section.getByRole('group', { name: 'Query parameters', exact: true })
    .getByRole('checkbox', { name: 'Required', exact: true }))
  await setArcoCheckbox(section.getByRole('checkbox', { name: 'Define ' + title.toLowerCase() + ' body', exact: true }))
  await locator(section, 'button', 'Add property').click()
  await section.getByLabel('Schema property name', { exact: true }).fill(bodyField)
  await section.getByLabel('Schema property name', { exact: true }).blur()
  await section.getByLabel(bodyField + ' type', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'integer' }).last().click()
  await setArcoCheckbox(section.getByRole('group', { name: 'Body schema', exact: true }).getByRole('checkbox', { name: 'Required', exact: true }))
}

async function bindRequest(index, source, target) {
  await button(admin, 'Add binding')
  await admin.getByLabel('Binding target').nth(index).fill(target)
  await admin.getByLabel('Binding source field').nth(index).fill(source)
}

async function apiSection(name) {
  await admin.getByRole('navigation', { name: 'API editor sections' }).getByText(name, { exact: true }).click()
}

async function activateSigningKey(upstream, initialKey) {
  let issued = initialKey
  if (!issued) {
    await button(admin, 'Signing credentials')
    issued = await (
      await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/credentials', 'Generate signing key', 201)
    ).json()
  }
  assert.ok(/^[a-f0-9-]{36}$/.test(issued.id), 'Expected a credential ID')
  assert.ok(/^[a-zA-Z0-9_-]{43}$/.test(issued.secret), 'Expected a one-time HS256 key')
  await admin.getByText('This signing secret is shown only once.', { exact: true }).waitFor()
  const verification = { secret: issued.secret, audience: upstream.identifier }
  await writeFile(join(settings.FIXTURE_KEYS_DIR, issued.id), JSON.stringify(verification), { mode: 0o600, flag: 'wx' })
  await button(admin, 'Hide saved secret')
  await admin.getByText(issued.secret, { exact: true }).waitFor({ state: 'detached' })
  await button(admin, 'Activate key')
  await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/credentials/' + issued.id + '/activate', 'Confirm activation', 204)
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
}

async function publishUpstream(id, note) {
  await button(admin, 'Preview release')
  await admin.getByLabel('Notes').fill(note)
  const response = await submit(admin, '/manage/admin/upstreams/' + id + '/publish', 'Publish upstream')
  const release = await response.json()
  await waitForGateway(release)
  return release
}

async function waitForGateway(release) {
  assert.ok(release.version_id > 0 && release.generation > 0, 'Expected a committed release')
  await admin.getByText('Loaded release #' + release.version_id, { exact: false }).waitFor()
}

try {
  await admin.goto(consoleOrigin)
  await admin.waitForURL('**/oauth/authorize?**')
  await admin.getByLabel('Email', { exact: true }).fill(operator)
  await admin.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
  assert.equal(await admin.getByLabel('邮箱', { exact: true }).inputValue(), operator)
  assert.equal(await admin.locator('html').getAttribute('lang'), 'zh-CN')
  await admin.reload()
  await admin.getByRole('combobox', { name: '语言' }).selectOption('en')
  await portal.goto(portalOrigin)
  await locator(portal, 'heading', 'Developer Portal').waitFor()
  await locator(admin, 'heading', 'Admin Console').waitFor()
  const secondAdminTab = await adminContext.newPage()
  try {
    await secondAdminTab.goto(consoleOrigin + '/#settings')
    await locator(secondAdminTab, 'heading', 'Admin Console').waitFor()
    const callback = admin.waitForRequest(request =>
      new URL(request.url()).pathname === '/auth/return')
    await admin.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
    await admin.getByLabel('邮箱', { exact: true }).fill(operator)
    await admin.getByLabel('密码', { exact: true }).fill(initialPassword)
    await button(admin, '登录')
    await locator(admin, 'heading', '概览').waitFor()
    assert.equal(await admin.locator('html').getAttribute('lang'), 'zh-CN')
    await admin.getByRole('combobox', { name: '语言' }).selectOption('en')
    await locator(admin, 'heading', 'Overview').waitFor()
    await secondAdminTab.getByLabel('Email', { exact: true }).fill(operator)
    await secondAdminTab.getByLabel('Password', { exact: true }).fill(initialPassword)
    await button(secondAdminTab, 'Sign in')
    await locator(secondAdminTab, 'heading', 'Settings').waitFor()
    await secondAdminTab.goto((await callback).url())
    await locator(secondAdminTab, 'heading', 'Admin Console').waitFor()
    await secondAdminTab.getByRole('alert').getByText('Your sign-in session expired. Sign in again.', { exact: true }).waitFor()
  } finally {
    await secondAdminTab.close()
  }
  await admin.setViewportSize({ width: 1920, height: 1080 })
  const wideLayout = await admin.evaluate(() => {
    const workspace = document.querySelector('.work-body')?.getBoundingClientRect()
    const content = document.querySelector('.content')?.getBoundingClientRect()
    const heading = document.querySelector('.content .page-title')?.getBoundingClientRect()
    return { workspace: workspace?.width ?? 0, content: content?.width ?? 0, heading: heading?.width ?? 0 }
  })
  assert.ok(wideLayout.workspace > 1600, 'Expected a wide workspace')
  assert.ok(wideLayout.content >= wideLayout.workspace - 2, 'Content should fill the available workspace')
  assert.ok(wideLayout.heading >= wideLayout.workspace - 48, 'Content should retain only normal side margins')
  await admin.setViewportSize({ width: 1360, height: 900 })
  await link(admin, 'Settings')
  await admin.getByLabel('Platform name', { exact: true }).fill('Browser Test Open API')
  await admin.getByLabel('Support email', { exact: true }).fill('support@fixture.invalid')
  await admin.getByLabel('Application token lifetime (seconds)', { exact: true }).fill('450')
  await admin.getByLabel('Default request timeout (ms)', { exact: true }).fill('5000')
  await admin.getByLabel('Default rate limit per application (requests/min)', { exact: true }).fill('90')
  await submit(admin, '/manage/admin/settings', 'Save settings')
  await admin.locator('.side-brand').getByText('Browser Test Open API', { exact: true }).waitFor()
  await portal.reload()
  await portal.locator('.brand').getByText('Browser Test Open API', { exact: true }).waitFor()
  assert.equal(await locator(portal, 'link', 'Contact support').getAttribute('href'), 'mailto:support@fixture.invalid')

  await link(admin, 'APIs')
  await admin.getByText('No APIs configured', { exact: true }).waitFor()

  await link(admin, 'API groups')
  await button(admin, 'New group')
  await admin.getByLabel('Name', { exact: true }).fill('Browser Protocol')
  await submit(admin, '/manage/admin/groups', 'Save', 201)
  await row(admin, 'Browser Protocol')
  await link(admin, 'Upstreams')
  await admin.getByText('No upstreams registered', { exact: true }).waitFor()
  await button(admin, 'Register upstream')
  await admin.getByLabel('Upstream name').fill('Browser Fixture')
  await admin.getByLabel('Service address', { exact: true }).fill('http://fixture:8080')
  assert.equal(await admin.getByLabel('Allowed CIDRs').isVisible(), false)
  await admin.getByText('Advanced settings', { exact: true }).click()
  await admin.getByLabel('Health check path').fill('/health')
  const registered = await submit(admin, '/manage/admin/upstreams', 'Register', 201)
  assert.deepEqual(registered.request().postDataJSON().allow_cidrs, [])
  const upstream = await registered.json()
  assert.match(upstream.identifier, /^upstream-[a-f0-9-]{36}$/)
  await activateSigningKey(upstream, upstream.credential)
  await locator(admin, 'heading', 'Browser Fixture').waitFor()
  await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/test', 'Test connection')
  await admin.getByText('Connection succeeded', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  const originalUpstreamRelease = await publishUpstream(upstream.id, 'Original browser upstream')

  await link(admin, 'APIs')
  await button(admin, 'New API')
  await admin.getByLabel('API Name').fill('Browser Echo')
  admin.once('dialog', dialog => dialog.dismiss())
  await link(admin, 'API groups')
  await locator(admin, 'heading', 'New API').waitFor()
  assert.equal(await admin.getByLabel('API Name').inputValue(), 'Browser Echo')
  await admin.getByLabel('API group', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'Browser Protocol' }).last().click()
  await admin.getByLabel('Public method', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'POST' }).last().click()
  await admin.getByLabel('Public path').fill('/api/v1/browser/{segment}')
  await admin.getByLabel('Upstream', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'Browser Fixture' }).last().click()
  await admin.getByLabel('Upstream method', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'POST' }).last().click()
  await admin.getByLabel('Upstream path').fill('/protocol/{segment}')
  const endpoint = admin.locator('#api-base')
  await endpoint.getByText('Advanced settings', { exact: true }).click()
  await endpoint.getByLabel('Request timeout (ms)', { exact: true }).fill('1')
  await endpoint.getByText('Advanced settings', { exact: true }).click()
  await apiSection('Public request')
  await button(admin, 'Save draft')
  await endpoint.waitFor({ state: 'visible' })
  const timeout = endpoint.getByLabel('Request timeout (ms)', { exact: true })
  await timeout.waitFor({ state: 'visible' })
  assert.equal(await timeout.evaluate(element => element === document.activeElement), true)
  await timeout.fill('5000')
  await endpoint.getByText('Advanced settings', { exact: true }).click()
  await apiSection('Public request')
  await declareRequest(admin.locator('#api-request-public'), 'Public request', 'in', 'input')
  await apiSection('Upstream request')
  await declareRequest(admin.locator('#api-request-upstream'), 'Upstream request', 'out', 'value')
  await apiSection('Bindings')
  await bindRequest(0, 'path.segment', 'path.segment')
  await bindRequest(1, 'query.in', 'query.out')
  await bindRequest(2, 'body.input', 'body.value')
  await admin.getByLabel('Binding target').nth(2).fill('')
  await apiSection('Public response')
  await button(admin, 'Save draft')
  await admin.locator('#api-bindings').waitFor({ state: 'visible' })
  assert.equal(await admin.getByLabel('Binding target').nth(2).evaluate(element => element === document.activeElement), true)
  await admin.getByLabel('Binding target').nth(2).fill('body.value')
  await apiSection('Public response')
  const response = admin.locator('#api-response')
  await locator(response, 'checkbox', 'Define response data').check()
  await locator(response, 'button', 'Add property').click()
  await response.getByLabel('Schema property name', { exact: true }).fill('value')
  await response.getByLabel('Schema property name', { exact: true }).blur()
  await response.getByLabel('value type', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'integer' }).last().click()
  await setArcoCheckbox(response.getByRole('group', { name: 'Data schema', exact: true }).getByRole('checkbox', { name: 'Required', exact: true }))
  await locator(response, 'button', 'Add mapped property').click()
  await response.getByLabel('Response mapping property', { exact: true }).fill('value')
  await response.getByLabel('Response mapping property', { exact: true }).blur()
  await response.getByLabel('value source path', { exact: true }).fill('result.value')
  const created = await (await submit(admin, '/manage/admin/apis', 'Save draft', 201)).json()
  await row(admin, 'Browser Echo')
  await admin.getByRole('button', { name: 'More actions for Browser Echo' }).click()
  await button(admin, 'Disable')
  await admin.getByText('Disable Browser Echo', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Cancel').click()
  await button(admin, 'Test API')
  await admin.getByLabel('Public input (JSON)', { exact: true }).fill(JSON.stringify({ path: { segment: 'browser' }, query: { in: 'portal' }, body: { input: 12 } }))
  await admin.getByLabel('Upstream fixture (JSON)', { exact: true }).fill(JSON.stringify({ result: { value: 12 } }))
  const simulation = await (await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Run simulation')).json()
  assert.equal(simulation.response.status, 200)
  assert.deepEqual(simulation.response.data, { value: 12 })
  for (const label of ['Public input', 'Upstream request', 'Upstream response', 'Public response']) {
    await locator(admin, 'button', label).waitFor()
  }
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'Invoke the registered upstream' }).last().click()
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Confirm the configured upstream/ }))
  const liveTest = await (await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Send live request')).json()
  assert.equal(liveTest.response.status, 200)
  assert.deepEqual(liveTest.response.data, { value: 12 })
  await button(admin, 'Back to APIs')

  await button(admin, 'Import API')
  await admin.getByLabel('Format', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'JSON request / response example' }).last().click()
  await admin.getByLabel('API group', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'Browser Protocol' }).last().click()
  await admin.getByLabel('Upstream', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'Browser Fixture' }).last().click()
  await admin.getByLabel('Source document').fill(JSON.stringify({
    name: 'Imported candidate', method: 'POST', path: '/api/v1/candidate/{id}',
    request: { input: 1, internal: 'fixture-only' }, response: { value: 1, internal: 'fixture-only' },
  }))
  const imported = await (await submit(admin, '/manage/admin/import', 'Preview import')).json()
  assert.equal(imported.candidates.length, 1)
  await button(admin, 'Review draft')
  assert.equal(await admin.getByLabel('API Name', { exact: true }).inputValue(), 'Imported candidate')
  await apiSection('Public request')
  assert.equal(await locator(admin, 'checkbox', 'Include path.id').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Include body.input').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Include body.internal').isChecked(), false)
  await apiSection('Bindings')
  await admin.getByText('Add bindings for required upstream fields.', { exact: true }).waitFor()
  await apiSection('Public request')
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include path.id'))
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include body.input'))
  await admin.getByRole('group', { name: 'Public request fields from import', exact: true })
    .getByText('body.input', { exact: true }).waitFor()
  assert.deepEqual(await admin.getByLabel('Binding target', { exact: true }).evaluateAll(
    (inputs) => inputs.map((input) => input.value),
  ), ['path.id', 'body.input'])
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include body.input'), false)
  assert.deepEqual(await admin.getByLabel('Binding target', { exact: true }).evaluateAll(
    (inputs) => inputs.map((input) => input.value),
  ), ['path.id'])
  await apiSection('Public response')
  assert.equal(await locator(admin, 'checkbox', 'Expose value').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Expose internal').isChecked(), false)
  await setArcoCheckbox(locator(admin, 'checkbox', 'Expose value'))
  await admin.getByRole('group', { name: 'Public response data', exact: true }).getByText('data.value', { exact: true }).waitFor()
  assert.deepEqual(await admin.getByLabel('Response mapping property', { exact: true }).evaluateAll(
    (inputs) => inputs.map((input) => input.value),
  ), ['value'])
  admin.once('dialog', dialog => dialog.accept())
  await button(admin, 'Back to candidates')
  await button(admin, 'Back to APIs')
  assert.equal(await admin.getByRole('row').filter({ hasText: 'Imported candidate' }).count(), 0)

  await link(admin, 'Publish release')
  await button(admin, 'Publish release')
  await admin.getByRole('dialog').getByText('Browser Echo', { exact: true }).waitFor()
  await admin.getByLabel('Notes').fill('Browser acceptance release')
  await locator(admin.getByRole('dialog'), 'button', 'Publish release').click()
  await row(admin, 'Browser acceptance release')

  await link(admin, 'Management applications')
  await button(admin, 'New management application')
  await admin.getByLabel('Name', { exact: true }).fill('Browser management application')
  await setArcoCheckbox(admin.getByLabel('MCP', { exact: true }))
  await setArcoCheckbox(admin.getByLabel('apis:read', { exact: true }))
  const management = await (await submit(admin, '/manage/admin/management-clients', 'Save application', 201)).json()
  await locator(await row(admin, management.name), 'button', 'Credentials').click()
  const credentialPath = '/manage/admin/management-clients/' + management.id + '/credentials'
  const managementCredential = await (await submit(admin, credentialPath, 'Issue credential', 201)).json()
  await admin.getByLabel('Client secret', { exact: true }).waitFor()
  assert.equal(await admin.getByLabel('Client secret', { exact: true }).inputValue(), managementCredential.client_secret)
  await button(admin, 'Revoke')
  await submit(admin, credentialPath + '/' + managementCredential.credential_id, 'Revoke credential', 204)
  await admin.getByText('Revoked', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()

  await link(admin, 'API bundles')
  await button(admin, 'Export APIs')
  await admin.getByLabel('Bundle name').fill('browser-transfer')
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Browser Echo/ }))
  const bundleDownload = admin.waitForEvent('download')
  const exported = await (await submit(admin, '/manage/admin/bundles/export', 'Download bundle')).json()
  assert.equal((await bundleDownload).suggestedFilename(), 'browser-transfer.sonaops.json')
  await admin.getByLabel('Bundle file').setInputFiles({
    name: 'browser-transfer.sonaops.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(exported)),
  })
  const reviewed = await (await submit(admin, '/manage/admin/bundles/plan', 'Preview import', 201)).json()
  assert.equal(reviewed.changes[0].action, 'unchanged')
  assert.deepEqual(Object.keys(exported).sort(), ['api_version', 'apis', 'groups', 'kind', 'name'])
  await submit(admin, '/manage/admin/change-sets/' + reviewed.id + '/publish', 'Publish changes')

  await link(admin, 'Developers')
  await button(admin, 'Create developer')
  const createDeveloper = locator(admin, 'dialog', 'Create developer')
  const developerName = createDeveloper.getByLabel('Name', { exact: true })
  const developerType = createDeveloper.getByRole('combobox', { name: 'Type' })
  await developerType.selectOption('organization')
  assert.equal(await developerName.getAttribute('placeholder'), 'e.g. Northstar Systems')
  await developerType.selectOption('individual')
  await admin.setViewportSize({ width: 320, height: 800 })
  assert.ok((await createDeveloper.getByRole('combobox', { name: 'Language' }).boundingBox()).width >= 82)
  await admin.setViewportSize({ width: 1360, height: 900 })
  await createDeveloper.getByRole('button', { name: 'Create and generate password' }).click()
  await createDeveloper.getByText('Enter a developer name.', { exact: true }).waitFor()
  await createDeveloper.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
  const chineseDialog = locator(admin, 'dialog', '创建开发者')
  await chineseDialog.getByText('请输入开发者名称。', { exact: true }).waitFor()
  await chineseDialog.getByRole('combobox', { name: '语言' }).selectOption('en')
  assert.equal(await developerName.getAttribute('placeholder'), 'e.g. Jamie Chen')
  assert.equal(await createDeveloper.getByLabel('Contact', { exact: true }).count(), 0)
  assert.equal(await createDeveloper.getByLabel('Phone', { exact: true }).count(), 0)
  await developerName.fill('Browser Developer')
  await createDeveloper.getByLabel('Sign-in email', { exact: true }).fill(developer)
  await createDeveloper.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
  assert.equal(await chineseDialog.getByLabel('名称', { exact: true }).inputValue(), 'Browser Developer')
  assert.equal(await chineseDialog.getByLabel('名称', { exact: true }).getAttribute('placeholder'), '例如，张晓')
  assert.equal(await chineseDialog.getByLabel('登录邮箱', { exact: true }).inputValue(), developer)
  await chineseDialog.getByRole('combobox', { name: '语言' }).selectOption('en')
  const developerResponse = await submit(admin, '/manage/admin/developers', 'Create and generate password', 201)
  const payload = developerResponse.request().postDataJSON()
  assert.equal(Object.hasOwn(payload, 'contact'), false)
  assert.equal(Object.hasOwn(payload, 'phone'), false)
  const developerAccount = await developerResponse.json()
  await admin.getByText(developerAccount.initial_password, { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  await admin.getByText(developerAccount.initial_password, { exact: true }).waitFor({ state: 'detached' })
  await button(admin, 'Create developer')
  await createDeveloper.getByLabel('Name', { exact: true }).fill('Duplicate developer')
  await createDeveloper.getByLabel('Sign-in email', { exact: true }).fill(developer)
  const conflict = await submit(admin, '/manage/admin/developers', 'Create and generate password', 409)
  assert.equal((await conflict.json()).code, 'DEVELOPER_ACCOUNT_CONFLICT')
  await createDeveloper.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
  await chineseDialog.getByText('登录邮箱已被使用，请换一个邮箱。', { exact: true }).waitFor()
  await chineseDialog.getByRole('combobox', { name: '语言' }).selectOption('en')
  await createDeveloper.getByRole('button', { name: 'Cancel' }).click()
  const developerPassword = '12345678'
  await completeInitialLogin(portal, developer, developerAccount.initial_password, developerPassword)
  await link(portal, 'API documentation')
  await portal.getByText('No available APIs', { exact: true }).waitFor()

  await (await row(admin, 'Browser Developer')).getByRole('button', { name: 'Manage developer' }).click()
  await button(admin, 'Edit API grants')
  await setArcoCheckbox(locator(admin, 'checkbox', 'Browser Echo'))
  const grantPath = '/manage/admin/developers/' + developerAccount.id + '/apis'
  await submit(admin, grantPath, 'Save grants', 204)
  await link(portal, 'My Applications')
  await portal.getByText('No applications yet', { exact: true }).waitFor()
  await button(portal, 'Create application')
  await portal.getByLabel('Application name').fill('Browser Application')
  portal.once('dialog', dialog => dialog.dismiss())
  await locator(portal.getByRole('dialog'), 'button', 'Cancel').click()
  assert.equal(await portal.getByLabel('Application name').inputValue(), 'Browser Application')
  await portal.getByText('API scope', { exact: true }).click()
  await setArcoCheckbox(locator(portal, 'checkbox', 'Browser Echo'))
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
  await locator(portal, 'heading', 'Browser Echo').waitFor()
  const download = portal.waitForEvent('download')
  await link(portal, 'Download OpenAPI')
  const file = await download
  const specification = JSON.parse(await readFile(await file.path(), 'utf8'))
  assert.ok(specification.paths['/api/v1/browser/{segment}'].post)

  const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
    method: 'POST',
    headers: {
      Authorization:
        'Basic ' + Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
    },
    body: new URLSearchParams({ grant_type: 'client_credentials' }),
  })
  assert.equal(tokenResponse.status, 200)
  const access = await tokenResponse.json()
  assert.equal(access.expires_in, 450, 'New tokens use the configured lifetime')
  const token = access.access_token
  await button(portal, 'Open debugger')
  assert.match(await portal.getByLabel('API', { exact: true }).first().textContent(), /POST\s+\/api\/v1\/browser\/\{segment\}/)
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token').fill(token)
  await portal.getByText('Parameters', { exact: true }).click()
  await portal.getByLabel('Path parameter segment').fill('browser')
  await portal.getByLabel('Query parameters').fill('in=portal')
  await portal.getByText('Body', { exact: true }).click()
  await portal.getByLabel('JSON body').fill('{"input": 12}')
  await submit(portal, '/api/v1/browser/browser', 'Send request')
  await portal.getByText('HTTP 200', { exact: true }).waitFor()
  const envelope = JSON.parse(await portal.locator('.debug-response pre').textContent())
  assert.deepEqual(envelope.data, { value: 12 })
  assert.ok(envelope.request_id)
  await portal.getByText('Response headers', { exact: true }).click()
  await portal.locator('.debug-response').getByText('x-request-id', { exact: true }).waitFor()
  await portal.getByText('Response body', { exact: true }).click()

  await link(admin, 'Audit log')
  const auditRow = admin.getByRole('row').nth(1)
  const auditActor = await auditRow.locator('td').nth(1).locator('strong').innerText()
  assert.ok(auditActor.trim(), 'Expected an audit actor')
  await auditRow.getByRole('button', { name: 'View details' }).click()
  const auditDetails = admin.locator('.arco-drawer').filter({ hasText: 'Audit event details' })
  await auditDetails.waitFor({ state: 'visible' })
  assert.ok((await auditDetails.innerText()).includes(auditActor))
  await auditDetails.getByRole('button', { name: 'Close' }).click()
  await auditDetails.waitFor({ state: 'hidden' })

  await link(admin, 'Upstreams')
  await (await row(admin, 'Browser Fixture')).getByRole('button', { name: 'Manage' }).click()
  await (await row(admin, 'Browser Echo')).getByText('Published', { exact: true }).waitFor()
  await button(admin, 'Edit draft')
  await admin.getByLabel('Service address', { exact: true }).fill('http://fixture-secondary:8080')
  await admin.getByText('Advanced settings', { exact: true }).click()
  await admin.getByLabel('Allowed CIDRs').fill(settings.FIXTURE_SECONDARY_IP + '/32')
  await submit(admin, '/manage/admin/upstreams/' + upstream.id, 'Save draft')
  await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/test', 'Test connection')
  await admin.getByText('Connection succeeded', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  await publishUpstream(upstream.id, 'Change browser upstream address')
  await activateSigningKey(upstream)
  await submit(portal, '/api/v1/browser/browser', 'Send request')
  await button(admin, 'Roll back upstream')
  await admin.getByLabel('Previous release').first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: new RegExp('^#' + originalUpstreamRelease.version_id + ' ·') }).last().click()
  const rollback = await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/rollback', 'Confirm rollback')
  await waitForGateway(await rollback.json())
  await submit(portal, '/api/v1/browser/browser', 'Send request')

  await link(admin, 'Developers')
  await (await row(admin, 'Browser Developer')).getByRole('button', { name: 'Manage developer' }).click()
  await button(admin, 'Edit API grants')
  await setArcoCheckbox(locator(admin, 'checkbox', 'Browser Echo'), false)
  await admin.getByRole('dialog').getByText('Browser Application', { exact: true }).waitFor()
  await submit(admin, grantPath, 'Save grants', 204)
  await submit(portal, '/api/v1/browser/browser', 'Send request', 403)
  await portal.getByText('HTTP 403', { exact: true }).waitFor()
  await portal.getByText('Authentication', { exact: true }).click()
  await button(portal, 'Clear token')
  assert.equal(await portal.getByLabel('Bearer token').inputValue(), '')
  await link(portal, 'API documentation')
  await portal.getByText('No available APIs', { exact: true }).waitFor()
  await link(portal, 'Account')
  await button(portal, 'Change password')
  await portal.getByLabel('Current password', { exact: true }).fill(developerPassword)
  const nextDeveloperPassword = randomBytes(24).toString('base64url')
  await portal.getByLabel('New password', { exact: true }).fill(nextDeveloperPassword)
  await submit(portal, '/auth/account', 'Save password', 204)
  await login(portal, developer, nextDeveloperPassword)
  await link(portal, 'Account')
  await button(portal, 'Sign out on all devices')
  await submit(portal, '/auth/logout-all', 'Confirm sign-out', 204)
  await login(portal, developer, nextDeveloperPassword)
  await portal.setViewportSize({ width: 390, height: 844 })
  await button(portal, 'Open navigation')
  await link(portal, 'Getting started')
  await locator(portal, 'heading', 'Getting started').waitFor()
  await link(admin, 'Settings')
  const updatedOperator = 'new-operator@fixture.invalid'
  const updatedPassword = randomBytes(24).toString('base64url')
  await button(admin, 'Change email')
  await admin.getByLabel('New sign-in email', { exact: true }).fill(updatedOperator)
  await admin.getByLabel('Current password', { exact: true }).fill(initialPassword)
  await submit(admin, '/auth/account', 'Save email', 204)
  await login(admin, updatedOperator, initialPassword)
  await link(admin, 'Settings')
  await button(admin, 'Change password')
  await admin.getByLabel('Current password', { exact: true }).fill(initialPassword)
  await admin.getByLabel('New password', { exact: true }).fill(updatedPassword)
  await submit(admin, '/auth/account', 'Save password', 204)
  await login(admin, updatedOperator, updatedPassword)
  assert.deepEqual(errors, [])
  console.log(
    'PASS Chromium console and portal: administrator setup, live settings, private upstream, structured API, simulation and live test, import field selection, release diff, direct grants, scoped application, mapped request, address change, key rotation, rollback, revocation, account editing and mobile navigation',
  )
} catch (error) {
  console.error(progress.slice(-16).join('\n'))
  throw error
} finally {
  await browser.close()
}
