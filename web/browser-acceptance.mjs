import assert from 'node:assert/strict'
import { acceptDebugConfirmations } from './debug-confirmations.mjs'
import {
  checkPortalDebugDrafts,
  checkPortalDebugTaskContext,
} from './portal-debug-drafts-browser.mjs'
import { checkM7 } from './m7-browser-acceptance.mjs'
import { checkFormatChanges } from './format-change-browser.mjs'
import { checkPortalCredentials } from './portal-credentials-browser.mjs'
import { checkPortalApplicationScope } from './portal-application-scope-browser.mjs'
import { checkTemporaryLogin } from './temporary-login-browser.mjs'
import { checkTemporaryRecovery } from './temporary-recovery-browser.mjs'
import { checkAccountRecovery } from './account-recovery-browser.mjs'
import { checkAccountMenu } from './account-menu-browser.mjs'
import { checkSettingsAccountDraft } from './settings-account-browser.mjs'
import { checkAdminDrafts } from './admin-drafts-browser.mjs'
import { checkBundleDrafts } from './bundle-drafts-browser.mjs'
import { checkSharedUI } from './shared-ui-browser.mjs'
import { checkSettingsDraft } from './settings-draft-browser.mjs'
import { checkWebhookDraft } from './webhook-draft-browser.mjs'
import { checkCallLogs } from './call-logs-browser.mjs'
import { checkCatalogLinks } from './catalog-links-browser.mjs'
import { checkPortalOnboarding } from './portal-onboarding-browser.mjs'
import { checkNativeTable } from './native-table-browser.mjs'
import { checkValidationContrast } from './validation-contrast-browser.mjs'
import { checkSecretInputs } from './secret-input-browser.mjs'
import { checkSigningSecret } from './signing-secret-browser.mjs'
import { checkConsoleSecretRecovery } from './console-secret-recovery-browser.mjs'
import { checkRegistrationRecovery } from './registration-recovery-browser.mjs'
import { checkRowActions } from './row-actions-browser.mjs'
import { checkDataTable } from './data-table-browser.mjs'
import { checkReducedMotion } from './reduced-motion-browser.mjs'
import { checkResponsiveContent } from './responsive-content-browser.mjs'
import { checkWebhookToggle } from './webhook-toggle-browser.mjs'
import { checkHiddenDrawerFocus, checkNestedSecretFocus } from './hidden-drawer-focus-browser.mjs'
import { checkResponsiveHeader } from './header-responsive-browser.mjs'
import { checkConsumerVersionGuard } from './consumer-version-guard-browser.mjs'
import { checkContentContrast } from './content-contrast-browser.mjs'
import { checkResourceRowActions } from './resource-row-actions-browser.mjs'
import { checkSettingsResponsive } from './settings-responsive-browser.mjs'
import { checkCollapsedNavigation } from './collapsed-navigation-browser.mjs'
import { checkProjectionChange } from './projection-change-browser.mjs'
import { checkAPISelection } from './api-selection-browser.mjs'
import { checkCatalogLongContent } from './catalog-long-content-browser.mjs'
import { checkLogRowAccess } from './log-row-access-browser.mjs'
import { checkRequestParameterGuard } from './request-parameter-guard-browser.mjs'
import { checkAPITableScroll } from './api-table-scroll-browser.mjs'
import { checkAPISelectionIdentities } from './api-selection-identities-browser.mjs'
import { checkExpressionInputGuard } from './expression-input-guard-browser.mjs'
import { checkPortalCreatedOverflow } from './portal-created-overflow-browser.mjs'
import { checkNestedTableScroll } from './nested-table-scroll-browser.mjs'
import { checkPageTitles } from './page-title-browser.mjs'
import { checkSchemaPropertyGuard } from './schema-property-guard-browser.mjs'
import { checkRequestParameterAccess } from './request-parameter-access-browser.mjs'
import { checkUpstreamLongContent } from './upstream-long-content-browser.mjs'
import { checkGroupsRefresh } from './groups-refresh-browser.mjs'
import { checkConsoleRefreshGuards } from './console-refresh-guard-browser.mjs'
import { checkPortalReadonlyRefresh } from './portal-readonly-refresh-browser.mjs'
import { checkConsoleReadonlyRefresh } from './console-readonly-refresh-browser.mjs'
import { checkPortalRefresh } from './portal-refresh-browser.mjs'
import { checkSettingsRefresh } from './settings-refresh-browser.mjs'
import { checkDeveloperRefresh } from './developer-refresh-browser.mjs'
import { checkConsoleAccessRefresh } from './console-access-refresh-browser.mjs'
import { checkVersionsRefresh } from './versions-refresh-browser.mjs'
import { checkBundlesRefresh } from './bundles-refresh-browser.mjs'
import { checkAPIRefresh } from './api-refresh-browser.mjs'
import { checkUpstreamWebhookRefresh } from './upstream-webhook-refresh-browser.mjs'
import { checkPortalAccessLoss } from './portal-access-loss-browser.mjs'
import { checkUpstreamPendingSecret } from './upstream-secret-pending-browser.mjs'
import { checkCallLogsAccess } from './call-logs-access-browser.mjs'
import { checkCredentialChildAccess } from './credential-child-access-browser.mjs'
import { checkPortalScopeRefresh } from './portal-scope-refresh-browser.mjs'
import { checkConsoleDialogAccess } from './console-dialog-access-browser.mjs'
import { checkProfileRefresh } from './profile-refresh-browser.mjs'
import { checkWebhookHistoryRefresh } from './webhook-history-refresh-browser.mjs'
import { checkUpstreamReleaseRefresh } from './upstream-release-refresh-browser.mjs'
import { checkUpstreamAccessRetry } from './upstream-access-retry-browser.mjs'
import { checkUpstreamCredentialTransitions } from './upstream-credential-transition-browser.mjs'
import { checkPageRefreshNotice } from './page-refresh-notice-browser.mjs'
import { checkSourceChange } from './source-change-browser.mjs'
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
assert.match(
  settings.FIXTURE_SECONDARY_IP,
  /^10\.201\.\d+\.27$/,
  'Use an isolated secondary fixture',
)
assert.ok(settings.FIXTURE_KEYS_DIR, 'Use an isolated fixture key directory')
for (const name of ['CONSOLE_ORIGIN', 'PORTAL_ORIGIN', 'AUTH_ISSUER']) {
  assert.equal(new URL(settings[name]).hostname, '127.0.0.1')
}
const initialPassword = (
  await readFile(join(process.env.CONFIG_DIR, 'secrets/admin_password'), 'utf8')
).trimEnd()
assert.match(initialPassword, /^[0-9a-f]{24}$/, 'Expected a generated administrator password')
const consoleOrigin = settings.CONSOLE_ORIGIN
const portalOrigin = settings.PORTAL_ORIGIN
const operator = 'admin@sonaops.local'
const developer = 'browser-developer@fixture.invalid'
const browser = await chromium.launch({ channel: 'chromium' })
const adminContext = await browser.newContext({
  locale: 'en-US',
  viewport: { width: 1360, height: 900 },
  acceptDownloads: true,
})
const admin = await adminContext.newPage()
const portal = await browser.newPage({
  locale: 'en-US',
  viewport: { width: 1200, height: 830 },
  acceptDownloads: true,
})
admin.setDefaultTimeout(10_000)
portal.setDefaultTimeout(10_000)
const errors = []
const progress = []
for (const page of [admin, portal]) {
  page.on('response', (response) => {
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
  if ((await checkbox.isChecked()) !== checked) await checkbox.locator('..').click()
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
  if (!(await section.getByLabel(title + ' Path name', { exact: true }).count()))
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
  await duplicateName
    .locator('xpath=ancestor::tr[1]')
    .getByRole('button', { name: 'Remove parameter' })
    .click()
  await locator(section, 'button', 'Add query parameter').click()
  await section.getByLabel(title + ' Query name', { exact: true }).fill(query)
  await setArcoCheckbox(
    section
      .getByRole('group', { name: 'Query parameters', exact: true })
      .getByRole('checkbox', { name: /^Required: / }),
  )
  await setArcoCheckbox(
    section.getByRole('checkbox', { name: 'Define ' + title.toLowerCase() + ' body', exact: true }),
  )
  await locator(section, 'button', 'Add property').click()
  await section.getByLabel('Schema property name', { exact: true }).fill(bodyField)
  await section.getByLabel('Schema property name', { exact: true }).blur()
  await section
    .getByLabel(bodyField + ' type', { exact: true })
    .first()
    .click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'integer' }).last().click()
  await setArcoCheckbox(
    section
      .getByRole('group', { name: 'Body schema', exact: true })
      .getByRole('checkbox', { name: 'Required', exact: true }),
  )
}

async function bindRequest(index, source, target) {
  await button(admin, 'Add binding')
  await admin.getByLabel('Binding target').nth(index).fill(target)
  await admin.getByLabel('Binding source field').nth(index).fill(source)
}

async function apiSection(name) {
  name = ['Public request', 'Upstream request', 'Bindings'].includes(name)
    ? 'Request configuration'
    : ['Public response', 'Outcomes'].includes(name)
      ? 'Response configuration'
      : name
  await admin
    .getByRole('navigation', { name: 'API editor sections' })
    .getByText(name, { exact: true })
    .click()
}

async function activateSigningKey(upstream, initialKey) {
  let issued = initialKey
  if (!issued) {
    await button(admin, 'Signing credentials')
    issued = await (
      await submit(
        admin,
        '/manage/admin/upstreams/' + upstream.id + '/credentials',
        'Generate signing key',
        201,
      )
    ).json()
  }
  assert.ok(/^[a-f0-9-]{36}$/.test(issued.id), 'Expected a credential ID')
  assert.ok(/^[a-zA-Z0-9_-]{43}$/.test(issued.secret), 'Expected a one-time HS256 key')
  await admin.getByText('This signing secret is shown only once.', { exact: true }).waitFor()
  const signingDialog = admin.getByRole('dialog', { name: 'Signing credentials', exact: true })
  await signingDialog.getByRole('button', { name: 'Close', exact: true }).click()
  await admin
    .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    .getByRole('button', { name: 'Cancel', exact: true })
    .click()
  await admin.getByText(issued.secret, { exact: true }).waitFor()
  admin.once('dialog', (dialog) => dialog.dismiss())
  await admin.evaluate(() => {
    location.hash = '#overview'
  })
  await admin.getByText(issued.secret, { exact: true }).waitFor()
  assert.equal(
    await admin.evaluate(() =>
      window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
    ),
    false,
  )
  const verification = { secret: issued.secret, audience: upstream.identifier }
  await writeFile(join(settings.FIXTURE_KEYS_DIR, issued.id), JSON.stringify(verification), {
    mode: 0o600,
    flag: 'wx',
  })
  await button(admin, 'Hide saved secret')
  await admin.getByText(issued.secret, { exact: true }).waitFor({ state: 'detached' })
  await button(admin, 'Activate key')
  await submit(
    admin,
    '/manage/admin/upstreams/' + upstream.id + '/credentials/' + issued.id + '/activate',
    'Confirm activation',
    204,
  )
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
}

async function publishUpstream(id, note) {
  await button(admin, 'Preview release')
  await admin.getByLabel('Notes').fill(note)
  const response = await submit(
    admin,
    '/manage/admin/upstreams/' + id + '/publish',
    'Publish upstream',
  )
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
    const callback = admin.waitForRequest(
      (request) => new URL(request.url()).pathname === '/auth/return',
    )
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
    await secondAdminTab
      .getByRole('alert')
      .getByText('Your sign-in session expired. Sign in again.', { exact: true })
      .waitFor()
  } finally {
    await secondAdminTab.close()
  }
  await admin.setViewportSize({ width: 1920, height: 1080 })
  const wideLayout = await admin.evaluate(() => {
    const workspace = document.querySelector('.work-body')?.getBoundingClientRect()
    const content = document.querySelector('.content')?.getBoundingClientRect()
    const heading = document.querySelector('.content .page-title')?.getBoundingClientRect()
    return {
      workspace: workspace?.width ?? 0,
      content: content?.width ?? 0,
      heading: heading?.width ?? 0,
    }
  })
  assert.ok(wideLayout.workspace > 1600, 'Expected a wide workspace')
  assert.ok(
    wideLayout.content >= wideLayout.workspace - 2,
    'Content should fill the available workspace',
  )
  assert.ok(
    wideLayout.heading >= wideLayout.workspace - 64,
    'Content should retain only normal side margins',
  )
  await admin.setViewportSize({ width: 1360, height: 900 })
  await link(admin, 'Settings')
  await admin.getByLabel('Platform name', { exact: true }).fill('Browser Test Open API')
  await admin.getByLabel('Support email', { exact: true }).fill('support@fixture.invalid')
  await admin.getByLabel('Application token lifetime (seconds)', { exact: true }).fill('450')
  await admin.getByLabel('Default request timeout (ms)', { exact: true }).fill('5000')
  await admin
    .getByLabel('Default rate limit per application (requests/min)', { exact: true })
    .fill('90')
  await submit(admin, '/manage/admin/settings', 'Save settings')
  await admin.locator('.side-brand').getByText('Browser Test Open API', { exact: true }).waitFor()
  await portal.reload()
  await portal.locator('.brand').getByText('Browser Test Open API', { exact: true }).waitFor()
  assert.equal(
    await locator(portal, 'link', 'Contact support').getAttribute('href'),
    'mailto:support@fixture.invalid',
  )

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
  const upstreamUnloadBlocked = await admin.evaluate(() => {
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    return event.defaultPrevented
  })
  assert.equal(upstreamUnloadBlocked, true)
  admin.once('dialog', (dialog) => dialog.dismiss())
  await admin.keyboard.press('Escape')
  assert.equal(await admin.getByLabel('Upstream name').inputValue(), 'Browser Fixture')
  admin.once('dialog', (dialog) => dialog.dismiss())
  await admin.evaluate(() => {
    location.hash = '#overview'
  })
  await admin.waitForURL('**/#upstreams')
  assert.equal(await admin.getByLabel('Upstream name').inputValue(), 'Browser Fixture')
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
  admin.once('dialog', (dialog) => dialog.dismiss())
  await link(admin, 'API groups')
  await locator(admin, 'heading', 'New API').waitFor()
  assert.equal(await admin.getByLabel('API Name').inputValue(), 'Browser Echo')
  await admin.getByLabel('API group', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Protocol' })
    .last()
    .click()
  await admin.getByLabel('Public method', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'POST' }).last().click()
  await admin.getByLabel('Public path').fill('/api/v1/browser/{segment}')
  await admin.getByLabel('Upstream', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Fixture' })
    .last()
    .click()
  await admin.getByLabel('Upstream method', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'POST' }).last().click()
  await admin.getByLabel('Upstream path').fill('/protocol/{segment}')
  const endpoint = admin.locator('#api-base')
  await endpoint.getByText('Advanced settings', { exact: true }).click()
  await endpoint.getByLabel('Request timeout (ms)', { exact: true }).fill('5000')
  await endpoint.getByText('Advanced settings', { exact: true }).click()
  await apiSection('Public request')
  await declareRequest(admin.locator('#api-request-public'), 'Public request', 'in', 'input')
  await apiSection('Upstream request')
  await declareRequest(admin.locator('#api-request-upstream'), 'Upstream request', 'out', 'value')
  await apiSection('Bindings')
  assert.equal(await admin.getByLabel('Binding target').nth(0).inputValue(), 'path.segment')
  await bindRequest(1, 'query.in', 'query.out')
  await bindRequest(2, 'body.input', 'body.value')
  await apiSection('Public response')
  const response = admin.locator('#api-response')
  await locator(response, 'checkbox', 'Define response data').check()
  await locator(response, 'button', 'Add property').click()
  await response.getByLabel('Schema property name', { exact: true }).fill('value')
  await response.getByLabel('Schema property name', { exact: true }).blur()
  await response.getByLabel('value type', { exact: true }).first().click()
  await admin.locator('.arco-select-option:visible').filter({ hasText: 'integer' }).last().click()
  await setArcoCheckbox(
    response
      .getByRole('group', { name: 'Data schema', exact: true })
      .getByRole('checkbox', { name: 'Required', exact: true }),
  )
  await locator(response, 'button', 'Add mapped property').click()
  await response.getByLabel('Response mapping property', { exact: true }).fill('value')
  await response.getByLabel('Response mapping property', { exact: true }).blur()
  await response.getByLabel('value source path', { exact: true }).fill('result.value')
  const created = await (await submit(admin, '/manage/admin/apis', 'Save draft', 201)).json()
  await admin.getByRole('button', { name: /^More actions for Browser Echo \(/ }).click()
  await admin.getByText('Copy API', { exact: true }).click()
  assert.equal(await admin.getByLabel('Stable API key', { exact: true }).inputValue(), '')
  await admin.getByLabel('API Name', { exact: true }).fill('Browser Copy')
  await admin.getByLabel('Public path', { exact: true }).fill('/api/v1/browser-copy/{segment}')
  const copied = await (await submit(admin, '/manage/admin/apis', 'Save draft', 201)).json()
  assert.notEqual(copied.id, created.id)
  assert.notEqual(copied.key, created.key)

  await row(admin, 'Browser Echo')
  await admin.getByRole('button', { name: 'More actions for Browser Echo' }).click()
  await button(admin, 'Disable')
  await admin.getByText('Disable Browser Echo', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Cancel').click()
  await (await row(admin, 'Browser Echo')).getByRole('button', { name: /^Test API / }).click()
  await admin.getByLabel('Public input (JSON)', { exact: true }).fill(
    JSON.stringify({
      path: { segment: 'browser' },
      query: { in: 'portal' },
      body: { input: 12 },
    }),
  )
  await admin
    .getByLabel('Upstream fixture (JSON)', { exact: true })
    .fill(JSON.stringify({ result: { value: 12 } }))
  const simulation = await (
    await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Run simulation')
  ).json()
  assert.equal(simulation.response.status, 200)
  assert.deepEqual(simulation.response.data, { value: 12 })
  for (const label of [
    'Public input',
    'Upstream request',
    'Upstream response',
    'Public response',
  ]) {
    await locator(admin, 'button', label).waitFor()
  }
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Invoke the registered upstream' })
    .last()
    .click()
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Confirm the configured upstream/ }))
  const liveTest = await (
    await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Send live request')
  ).json()
  assert.equal(liveTest.response.status, 200)
  assert.deepEqual(liveTest.response.data, { value: 12 })
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to APIs')

  // Set up an unpublished SSE fixture, then verify real incremental rendering and cancellation.
  const streamRoute = await admin.evaluate(
    async ({ group, upstream, revision }) => {
      const schema = {
        type: 'object',
        properties: { text: { type: 'string' } },
        required: ['text'],
      }
      const response = await fetch('/manage/admin/apis', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: 'Browser Stream',
          group_id: group,
          upstream_id: upstream,
          upstream_revision: revision,
          method: 'GET',
          path: '/api/v1/browser/stream',
          upstream_method: 'GET',
          upstream_path: '/sse/cancel',
          timeout_ms: 3000,
          rate_per_minute: 60,
          public_request: { format: 'none' },
          upstream_request: { format: 'none' },
          bindings: [],
          public_response: {
            mode: 'events',
            format: 'sse',
            status: 200,
            events: {
              delta: {
                from: 'token',
                schema,
                mapping: { properties: { text: { from: 'content' } } },
              },
            },
          },
          outcome: { success_statuses: [200], errors: [] },
          stream_policy: {
            kind: 'subscription',
            resume: 'none',
            error_event: 'stream_error',
            first_event_timeout_ms: 0,
            idle_timeout_ms: 45000,
            heartbeat_interval_ms: 1000,
            max_duration_ms: 120000,
            max_event_bytes: 4096,
            max_events: 1000,
            max_bytes: 1048576,
          },
        }),
      })
      if (response.status !== 201) throw new Error(await response.text())
      return response.json()
    },
    { group: created.group_id, upstream: created.upstream_id, revision: created.upstream_revision },
  )
  await link(admin, 'API groups')
  await link(admin, 'APIs')
  await (await row(admin, 'Browser Stream')).getByRole('button', { name: /^Test API / }).click()
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Invoke the registered upstream' })
    .last()
    .click()
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Confirm the configured upstream/ }))
  await button(admin, 'Send live request')
  await admin.locator('pre').filter({ hasText: 'connected' }).waitFor()
  assert.ok(
    !(await admin.locator('pre').filter({ hasText: 'connected' }).textContent()).includes(
      'must-not-leak',
    ),
  )
  await button(admin, 'Back to APIs')
  await locator(admin, 'button', 'Stop').waitFor()
  await button(admin, 'Stop')
  await locator(admin, 'button', 'Stop').waitFor({ state: 'hidden' })
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to APIs')
  assert.ok(streamRoute.id)

  await button(admin, 'Import API')
  await admin.getByLabel('Format', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'JSON request / response example' })
    .last()
    .click()
  await admin.getByLabel('API group', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Protocol' })
    .last()
    .click()
  await admin.getByLabel('Upstream', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Fixture' })
    .last()
    .click()
  await admin.getByLabel('Source document').fill(
    JSON.stringify({
      name: 'Imported candidate',
      method: 'POST',
      path: '/api/v1/candidate/{id}',
      request: { input: 1, internal: 'fixture-only' },
      response: { value: 1, internal: 'fixture-only' },
    }),
  )
  admin.once('dialog', (dialog) => dialog.dismiss())
  await link(admin, 'Overview')
  assert.ok((await admin.getByLabel('Source document').inputValue()).includes('Imported candidate'))
  const imported = await (await submit(admin, '/manage/admin/import', 'Preview import')).json()
  assert.equal(imported.candidates.length, 1)
  await button(admin, 'Review draft')
  assert.equal(
    await admin.getByLabel('API Name', { exact: true }).inputValue(),
    'Imported candidate',
  )
  await apiSection('Public request')
  assert.equal(await locator(admin, 'checkbox', 'Include path.id').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Include body.input').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Include body.internal').isChecked(), false)
  await apiSection('Bindings')
  await admin.getByText('Add bindings for required upstream fields.', { exact: true }).waitFor()
  await apiSection('Public request')
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include path.id'))
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include body.input'))
  await admin
    .getByRole('group', { name: 'Public request fields from import', exact: true })
    .getByText('body.input', { exact: true })
    .waitFor()
  assert.deepEqual(
    await admin
      .getByLabel('Binding target', { exact: true })
      .evaluateAll((inputs) => inputs.map((input) => input.value)),
    ['path.id', 'body.input'],
  )
  await setArcoCheckbox(locator(admin, 'checkbox', 'Include body.input'), false)
  assert.deepEqual(
    await admin
      .getByLabel('Binding target', { exact: true })
      .evaluateAll((inputs) => inputs.map((input) => input.value)),
    ['path.id'],
  )
  await apiSection('Public response')
  assert.equal(await locator(admin, 'checkbox', 'Expose value').isChecked(), false)
  assert.equal(await locator(admin, 'checkbox', 'Expose internal').isChecked(), false)
  await setArcoCheckbox(locator(admin, 'checkbox', 'Expose value'))
  await admin
    .getByRole('group', { name: 'Public response data', exact: true })
    .getByText('data.value', { exact: true })
    .waitFor()
  assert.deepEqual(
    await admin
      .getByLabel('Response mapping property', { exact: true })
      .evaluateAll((inputs) => inputs.map((input) => input.value)),
    ['value'],
  )
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to candidates')
  admin.once('dialog', (dialog) => dialog.dismiss())
  await button(admin, 'Back to APIs')
  await admin.getByLabel('Source document').waitFor()
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to APIs')
  assert.equal(await admin.getByRole('row').filter({ hasText: 'Imported candidate' }).count(), 0)

  await button(admin, 'Import API')
  for (const [label, value] of [
    ['API group', 'Browser Protocol'],
    ['Upstream', 'Browser Fixture'],
  ]) {
    await admin.getByLabel(label, { exact: true }).first().click()
    await admin.locator('.arco-select-option:visible').filter({ hasText: value }).last().click()
  }
  const selectedImports = ['/api/v1/browser-import-alpha', '/api/v1/browser-import-beta']
  const openAPIDocument = {
    openapi: '3.1.0',
    info: { title: 'Browser import', version: '1.0.0' },
    paths: Object.fromEntries(
      selectedImports.map((path, index) => [
        path,
        {
          get: {
            summary: 'Selected browser import ' + (index + 1),
            responses: {
              200: {
                description: 'OK',
                content: {
                  'application/json': {
                    schema: { type: 'object', properties: { value: { type: 'string' } } },
                  },
                },
              },
            },
          },
        },
      ]),
    ),
  }
  openAPIDocument.paths['/api/v1/browser-import-unselected'] = {
    head: { responses: { 204: { description: 'No content' } } },
  }
  await admin.getByLabel('Source document').fill(JSON.stringify(openAPIDocument))
  const analyzedBatch = await (await submit(admin, '/manage/admin/import', 'Preview import')).json()
  assert.equal(analyzedBatch.candidates.length, 3)
  assert.equal(
    analyzedBatch.candidates.filter((candidate) => candidate.status === 'unsupported').length,
    1,
  )
  await admin
    .getByText('UNSUPPORTED_METHOD #/paths/~1api~1v1~1browser-import-unselected/head', {
      exact: true,
    })
    .waitFor()
  for (const path of selectedImports) {
    await admin
      .locator('.candidate')
      .filter({ hasText: 'GET ' + path })
      .getByRole('button', { name: 'Review draft' })
      .click()
    await apiSection('Public response')
    await setArcoCheckbox(locator(admin, 'checkbox', 'Expose value'))
    await button(admin, 'Keep reviewed operation')
    await setArcoCheckbox(
      locator(admin, 'checkbox', 'Approve public fields and select GET ' + path),
    )
  }
  const importedBatchPlan = await (
    await submit(admin, '/manage/admin/import/plan', 'Preview selected drafts')
  ).json()
  assert.equal(importedBatchPlan.drafts.length, 2)
  assert.ok(importedBatchPlan.digest)
  const importedBatch = await (
    await submit(admin, '/manage/admin/import/apply', 'Create selected drafts', 201)
  ).json()
  assert.deepEqual(importedBatch.map((api) => api.path).sort(), selectedImports)
  assert.ok(importedBatch.every((api) => !api.published))

  await link(admin, 'Publish release')
  await button(admin, 'Publish release')
  await setArcoCheckbox(admin.getByRole('dialog').getByRole('checkbox', { name: /^Browser Echo / }))
  await locator(admin.getByRole('dialog'), 'button', 'Preview changes').click()
  await admin.getByRole('dialog').getByText('Browser Echo', { exact: true }).last().waitFor()
  await admin.getByLabel('Asserted test case for Browser Echo', { exact: true }).fill(
    JSON.stringify({
      input: {
        path: { segment: 'browser' },
        query: { in: ['portal'] },
        headers: {},
        body: { input: 12 },
      },
      fixture: { status: 200, body: { result: { value: 12 } } },
      expected: { status: 200, code: 'OK', data: { value: 12 } },
      expected_upstream: {
        path: { segment: 'browser' },
        query: { out: ['portal'] },
        headers: {},
        body: { value: 12 },
        has_body: true,
      },
    }),
  )
  const sampleTest = admin.waitForResponse((res) =>
    /\/change-sets\/[^/]+\/test$/.test(new URL(res.url()).pathname),
  )
  await button(admin, 'Run candidate test')
  assert.equal((await (await sampleTest).json()).passed, true)
  const candidateReview = admin.waitForResponse((res) =>
    /\/change-sets\/[^/]+\/review$/.test(new URL(res.url()).pathname),
  )
  await button(admin, 'Review tested changes')
  assert.equal((await candidateReview).status(), 201)
  const mockPath = new URL((await candidateReview).url()).pathname.replace(/\/review$/, '/mock')
  const mockIssue = admin.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === mockPath && response.request().method() === 'POST',
  )
  await button(admin, 'Issue mock credential')
  const mockIssued = await mockIssue
  if (mockIssued.status() !== 201) {
    const problem = await mockIssued.json().catch(() => ({}))
    assert.fail(
      `Mock issuance returned ${mockIssued.status()}: ${problem.code || problem.message || 'unknown error'}`,
    )
  }
  const mock = await mockIssued.json()
  const mockToken = admin.getByLabel('Mock credential', { exact: true })
  assert.equal(await mockToken.getAttribute('type'), 'password')
  await admin.getByRole('button', { name: 'Show Mock credential', exact: true }).click()
  assert.equal(await mockToken.getAttribute('type'), 'text')
  const mockResponse = await fetch(mock.url, {
    method: mock.method,
    headers: { Authorization: 'Bearer ' + mock.token },
  })
  assert.equal(mockResponse.status, 200)
  assert.equal(mockResponse.headers.get('X-Sonaops-Mock'), 'true')
  assert.deepEqual((await mockResponse.json()).data, { value: 12 })
  await admin
    .getByRole('group', { name: 'Mock credential', exact: true })
    .getByRole('button', { name: 'Close', exact: true })
    .click()
  await mockToken.waitFor({ state: 'detached' })
  const secondMockIssue = admin.waitForResponse(
    (response) =>
      new URL(response.url()).pathname === mockPath && response.request().method() === 'POST',
  )
  await button(admin, 'Issue mock credential')
  assert.equal((await secondMockIssue).status(), 201)
  assert.equal(await mockToken.getAttribute('type'), 'password')
  await admin
    .getByRole('group', { name: 'Mock credential', exact: true })
    .getByRole('button', { name: 'Close', exact: true })
    .click()
  await mockToken.waitFor({ state: 'detached' })
  console.log('PASS M15 Chromium issuance and use of an isolated reviewed mock credential')
  await admin.getByLabel('Notes').fill('Browser acceptance release')
  await locator(admin.getByRole('dialog'), 'button', 'Publish release').click()
  await row(admin, 'Browser acceptance release')
  const releaseRow = admin.getByRole('row').filter({ hasText: 'Browser acceptance release' })
  assert.match(await releaseRow.innerText(), /Submitted|Deploying|Effective|Partially failed/)
  await releaseRow.getByRole('button', { name: 'View instances', exact: true }).click()
  const deploymentDialog = admin.getByRole('dialog', {
    name: 'Gateway deployment instances',
    exact: true,
  })
  await deploymentDialog.getByText('Loaded / required generation').first().waitFor()
  await deploymentDialog.getByText('Loaded digest').first().waitFor()
  await deploymentDialog.getByRole('button', { name: 'Close', exact: true }).click()

  // A real console operator has exact scopes and resource grants, independent of admin.
  await link(admin, 'Console operators')
  await button(admin, 'Create operator')
  const operatorEmail = 'editor@fixture.invalid'
  await admin.getByLabel('Sign-in email', { exact: true }).fill(operatorEmail)
  for (const scope of ['apis:read', 'apis:write', 'apis:simulate', 'groups:read', 'upstreams:read'])
    await setArcoCheckbox(admin.getByRole('checkbox', { name: scope, exact: true }))
  const operatorAccount = await (
    await submit(admin, '/manage/admin/operator-accounts', 'Save', 201)
  ).json()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  await admin
    .getByRole('dialog', { name: 'Leave the temporary password?' })
    .getByRole('button', { name: 'Continue', exact: true })
    .click()
  const operatorPermissions = [
    ...['apis:read', 'apis:write', 'apis:simulate'].map((scope) => ({
      scope,
      resource_kind: 'api',
      resource_id: created.id,
    })),
    { scope: 'groups:read', resource_kind: 'api_group', resource_id: created.group_id },
    { scope: 'upstreams:read', resource_kind: 'upstream', resource_id: created.upstream_id },
    { scope: 'apis:write', resource_kind: 'api_group', resource_id: created.group_id },
    { scope: 'apis:write', resource_kind: 'upstream', resource_id: created.upstream_id },
  ]
  await admin.evaluate(
    async ({ id, permissions }) => {
      const r = await fetch('/manage/admin/resource-permissions', {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ actor_type: 'operator_account', actor_key: id, permissions }),
      })
      if (r.status !== 204) throw new Error(await r.text())
    },
    { id: operatorAccount.id, permissions: operatorPermissions },
  )
  await link(admin, 'APIs')
  await link(admin, 'Console operators')
  await (await row(admin, operatorEmail))
    .getByRole('button', { name: `Resource permissions for ${operatorEmail}`, exact: true })
    .click()
  assert.equal(
    await admin.getByRole('dialog').getByLabel('Permission operation', { exact: true }).count(),
    operatorPermissions.length,
  )
  await submit(admin, '/manage/admin/resource-permissions', 'Save', 204)
  const operatorPage = await browser.newPage({
    locale: 'en-US',
    viewport: { width: 1300, height: 850 },
  })
  operatorPage.on('pageerror', (e) => errors.push(e.message))
  operatorPage.setDefaultTimeout(10000)
  await operatorPage.goto(consoleOrigin)
  await operatorPage.getByLabel('Email', { exact: true }).fill(operatorEmail)
  await operatorPage.getByLabel('Password', { exact: true }).fill(operatorAccount.initial_password)
  await button(operatorPage, 'Sign in')
  await locator(operatorPage, 'heading', 'Create your password').waitFor()
  await operatorPage.getByLabel('New password', { exact: true }).fill('Operator-test-password-123')
  await button(operatorPage, 'Save and sign in')
  await locator(operatorPage, 'heading', 'APIs').waitFor()
  assert.equal(
    await operatorPage.getByRole('link', { name: 'Console operators', exact: true }).count(),
    0,
  )
  assert.equal(await operatorPage.getByRole('button', { name: 'New API', exact: true }).count(), 0)
  assert.equal(await operatorPage.getByRole('row').filter({ hasText: 'Browser Copy' }).count(), 0)
  assert.equal(
    await operatorPage.getByRole('button', { name: 'Publish selected APIs', exact: true }).count(),
    0,
  )
  const limitedSession = await operatorPage.evaluate(async () =>
    (await fetch('/manage/session')).json(),
  )
  assert.equal(limitedSession.role, 'operator')
  assert.ok(
    limitedSession.permissions.some(
      (p) => p.resource_id === created.id && p.scope === 'apis:write',
    ),
  )
  await (await row(operatorPage, 'Browser Echo')).getByRole('button', { name: /^Edit / }).click()
  await operatorPage.getByLabel('API description', { exact: true }).fill('Scoped operator update')
  await submit(operatorPage, '/manage/admin/apis/' + created.id, 'Save draft')
  await (await row(operatorPage, 'Browser Echo'))
    .getByRole('button', { name: /^Test API / })
    .click()
  await operatorPage.getByLabel('Public input (JSON)', { exact: true }).fill(
    JSON.stringify({
      path: { segment: 'browser' },
      query: { in: 'portal' },
      body: { input: 12 },
    }),
  )
  await operatorPage
    .getByLabel('Upstream fixture (JSON)', { exact: true })
    .fill(JSON.stringify({ result: { value: 12 } }))
  const operatorSimulation = await (
    await submit(operatorPage, '/manage/admin/apis/' + created.id + '/test', 'Run simulation')
  ).json()
  assert.deepEqual(operatorSimulation.response.data, { value: 12 })
  const denied = await operatorPage.evaluate(
    async ({ copy, known }) => {
      const checks = [
        [
          '/manage/admin/apis/' + copy.id,
          'PUT',
          Object.fromEntries(
            [
              'name',
              'description',
              'group_id',
              'upstream_id',
              'upstream_revision',
              'method',
              'path',
              'upstream_method',
              'upstream_path',
              'timeout_ms',
              'rate_per_minute',
              'public_request',
              'upstream_request',
              'bindings',
              'public_response',
              'outcome',
              'generation',
            ]
              .filter((k) => copy[k] !== undefined)
              .map((k) => [k, copy[k]]),
          ),
        ],
        [
          '/manage/admin/apis/' + copy.id + '/test',
          'POST',
          {
            mode: 'simulate',
            upstream_status: 200,
            upstream_body: { result: { value: 12 } },
            path: { segment: 'browser' },
            query: { in: 'portal' },
            body: { input: 12 },
          },
        ],
        ['/manage/admin/publish/plan', 'POST', { api_ids: [known, copy.id] }],
        [
          '/manage/admin/change-sets/00000000-0000-4000-8000-000000000001/review',
          'POST',
          { revision: 'denied' },
        ],
        [
          '/manage/admin/change-sets/00000000-0000-4000-8000-000000000001/publish',
          'POST',
          { revision: 'denied', note: 'denied' },
        ],
      ]
      const statuses = []
      for (const [path, method, body] of checks) {
        const r = await fetch(path, {
          method,
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        })
        statuses.push(r.status)
      }
      return statuses
    },
    { copy: copied, known: created.id },
  )
  assert.deepEqual(denied, [403, 403, 403, 403, 403])
  operatorPage.once('dialog', (dialog) => dialog.accept())
  await button(operatorPage, 'Back to APIs')
  await (await row(operatorPage, 'Browser Echo')).getByRole('button', { name: /^Edit / }).click()
  await operatorPage.getByLabel('API description', { exact: true }).fill(created.description ?? '')
  await submit(operatorPage, '/manage/admin/apis/' + created.id, 'Save draft')
  await operatorPage.close()

  await link(admin, 'Management applications')
  await button(admin, 'New management application')
  await admin.getByLabel('Name', { exact: true }).fill('Browser management application')
  await setArcoCheckbox(admin.getByLabel('MCP', { exact: true }))
  await setArcoCheckbox(admin.getByLabel('apis:read', { exact: true }))
  const management = await (
    await submit(admin, '/manage/admin/management-clients', 'Save application', 201)
  ).json()
  await locator(
    await row(admin, management.name),
    'button',
    `Credentials ${management.name} (${management.client_id})`,
  ).click()
  const credentialPath = '/manage/admin/management-clients/' + management.id + '/credentials'
  const managementCredential = await (
    await submit(admin, credentialPath, 'Issue credential', 201)
  ).json()
  await admin.getByLabel('Client secret', { exact: true }).waitFor()
  assert.equal(
    await admin.getByLabel('Client secret', { exact: true }).inputValue(),
    managementCredential.client_secret,
  )
  await button(admin, 'Revoke')
  await submit(
    admin,
    credentialPath + '/' + managementCredential.credential_id,
    'Revoke credential',
    204,
  )
  await admin.getByText('Revoked', { exact: true }).waitFor()
  admin.once('dialog', (dialog) => dialog.accept())
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()

  await link(admin, 'API bundles')
  await button(admin, 'Export APIs')
  await admin.getByLabel('Bundle name').fill('browser-transfer')
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Browser Echo/ }))
  const bundleDownload = admin.waitForEvent('download')
  const exported = await (
    await submit(admin, '/manage/admin/bundles/export', 'Download bundle')
  ).json()
  assert.equal((await bundleDownload).suggestedFilename(), 'browser-transfer.sonaops.json')
  await admin.getByLabel('Bundle file').setInputFiles({
    name: 'browser-transfer.sonaops.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(exported)),
  })
  const reviewed = await (
    await submit(admin, '/manage/admin/bundles/plan', 'Preview import', 201)
  ).json()
  assert.equal(reviewed.changes[0].action, 'unchanged')
  assert.deepEqual(Object.keys(exported).sort(), [
    'api_version',
    'apis',
    'groups',
    'kind',
    'name',
    'schemas',
  ])
  assert.equal(exported.api_version, 'sonaops.io/v7')
  assert.deepEqual(exported.schemas, [])
  await submit(
    admin,
    '/manage/admin/change-sets/' + reviewed.id + '/review',
    'Review tested changes',
    201,
  )
  await submit(admin, '/manage/admin/change-sets/' + reviewed.id + '/publish', 'Publish changes')

  await link(admin, 'Developers')
  await admin.getByRole('link', { name: 'Skip to main content' }).focus()
  await admin.keyboard.press('Enter')
  assert.equal(
    await admin.evaluate(() => document.activeElement === document.querySelector('main')),
    true,
  )
  await button(admin, 'Create developer')
  const createDeveloper = locator(admin, 'dialog', 'Create developer')
  assert.equal(await createDeveloper.evaluate((el) => el === document.activeElement), true)
  await admin.keyboard.press('Shift+Tab')
  assert.equal(await createDeveloper.evaluate((el) => el.contains(document.activeElement)), true)
  await admin.keyboard.press('Escape')
  await createDeveloper.waitFor({ state: 'detached' })
  assert.equal(
    await locator(admin, 'button', 'Create developer')
      .first()
      .evaluate((el) => el === document.activeElement),
    true,
  )
  await button(admin, 'Create developer')
  const developerName = createDeveloper.getByLabel('Name', { exact: true })
  const developerType = createDeveloper.getByRole('combobox', { name: 'Type' })
  await developerType.selectOption('organization')
  assert.equal(await developerName.getAttribute('placeholder'), 'e.g. Northstar Systems')
  await developerType.selectOption('individual')
  await admin.setViewportSize({ width: 320, height: 800 })
  assert.equal(await createDeveloper.getByRole('combobox', { name: 'Language' }).count(), 0)
  await admin.setViewportSize({ width: 1360, height: 900 })
  await createDeveloper.getByRole('button', { name: 'Create and generate password' }).click()
  await createDeveloper.getByText('Enter a developer name.', { exact: true }).waitFor()
  await createDeveloper.getByRole('button', { name: 'Cancel', exact: true }).click()
  await admin.getByRole('combobox', { name: 'Language' }).selectOption('zh-CN')
  await button(admin, '创建开发者')
  const chineseDialog = locator(admin, 'dialog', '创建开发者')
  await chineseDialog.getByRole('button', { name: '创建并生成临时密码' }).click()
  await chineseDialog.getByText('请输入开发者名称。', { exact: true }).waitFor()
  assert.equal(
    await chineseDialog.getByLabel('名称', { exact: true }).getAttribute('placeholder'),
    '例如，张晓',
  )
  await chineseDialog.getByRole('button', { name: '取消', exact: true }).click()
  await admin.getByRole('combobox', { name: '语言' }).selectOption('en')
  await button(admin, 'Create developer')
  assert.equal(await developerName.getAttribute('placeholder'), 'e.g. Jamie Chen')
  assert.equal(await createDeveloper.getByLabel('Contact', { exact: true }).count(), 0)
  assert.equal(await createDeveloper.getByLabel('Phone', { exact: true }).count(), 0)
  await developerName.fill('Browser Developer')
  await createDeveloper.getByLabel('Sign-in email', { exact: true }).fill(developer)
  const developerResponse = await submit(
    admin,
    '/manage/admin/developers',
    'Create and generate password',
    201,
  )
  const payload = developerResponse.request().postDataJSON()
  assert.equal(Object.hasOwn(payload, 'contact'), false)
  assert.equal(Object.hasOwn(payload, 'phone'), false)
  const developerAccount = await developerResponse.json()
  await admin.getByText(developerAccount.initial_password, { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  await admin
    .getByRole('dialog', { name: 'Leave the temporary password?' })
    .getByRole('button', { name: 'Continue', exact: true })
    .click()
  await admin
    .getByText(developerAccount.initial_password, { exact: true })
    .waitFor({ state: 'detached' })
  await button(admin, 'Create developer')
  await createDeveloper.getByLabel('Name', { exact: true }).fill('Duplicate developer')
  await createDeveloper.getByLabel('Sign-in email', { exact: true }).fill(developer)
  const conflict = await submit(
    admin,
    '/manage/admin/developers',
    'Create and generate password',
    409,
  )
  assert.equal((await conflict.json()).code, 'DEVELOPER_ACCOUNT_CONFLICT')
  admin.once('dialog', (dialog) => dialog.accept())
  await createDeveloper.getByRole('button', { name: 'Cancel', exact: true }).click()
  const developerPassword = '12345678'
  await completeInitialLogin(
    portal,
    developer,
    developerAccount.initial_password,
    developerPassword,
  )
  await locator(portal, 'heading', 'Make your first API request').waitFor()
  await button(portal, 'Create application')
  await portal.getByLabel('Application name', { exact: true }).waitFor()
  await locator(portal.getByRole('dialog'), 'button', 'Cancel').click()
  await link(portal, 'API debugger')
  await portal.getByText('No available APIs', { exact: true }).waitFor()
  await button(portal, 'API documentation')
  await portal.getByText('No available APIs', { exact: true }).waitFor()

  await (await row(admin, 'Browser Developer'))
    .getByRole('button', { name: 'Manage developer' })
    .click()
  await button(admin, 'Edit API grants')
  await admin.getByRole('dialog').getByLabel('Business module', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Protocol' })
    .last()
    .click()
  await admin.getByRole('dialog').getByLabel('Upstream service', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Browser Fixture' })
    .last()
    .click()
  await button(admin, 'Select visible APIs')
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /^Browser Stream / }), false)
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /^Selected browser import 1 / }), false)
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /^Selected browser import 2 / }), false)
  assert.equal(await admin.getByRole('checkbox', { name: /^Browser Echo / }).isChecked(), true)
  assert.equal(await admin.getByRole('checkbox', { name: /^Browser Copy / }).isChecked(), true)
  const grantPath = '/manage/admin/developers/' + developerAccount.id + '/apis'
  await submit(admin, grantPath + '/preview', 'Preview changes', 201)
  assert.equal(await admin.getByText('Direct grants updated', { exact: true }).count(), 0)
  await submit(admin, grantPath, 'Save grants', 204)
  await admin.getByText('Direct grants updated', { exact: true }).waitFor()
  const explicitGrants = await admin.evaluate(
    async (path) => (await fetch(path, { credentials: 'same-origin' })).json(),
    '/manage/admin/developers/' + developerAccount.id,
  )
  assert.deepEqual(new Set(explicitGrants.api_ids), new Set([created.id, copied.id]))
  await portal.route(
    '**/manage/portal/applications',
    (route) =>
      route.fulfill({
        status: 503,
        json: { code: 'UNAVAILABLE', message: 'Applications temporarily unavailable' },
      }),
    { times: 1 },
  )
  await link(portal, 'My Applications')
  await portal.getByRole('alert').getByText('Applications temporarily unavailable').waitFor()
  assert.equal(await portal.getByText('No applications yet', { exact: true }).count(), 0)
  assert.equal(await locator(portal, 'button', 'Create application').count(), 0)
  await button(portal, 'Refresh')
  await portal.getByText('No applications yet', { exact: true }).waitFor()
  await button(portal, 'Create application')
  await portal.getByLabel('Application name').fill('Browser Application')
  portal.once('dialog', (dialog) => dialog.dismiss())
  await locator(portal.getByRole('dialog'), 'button', 'Cancel').click()
  assert.equal(await portal.getByLabel('Application name').inputValue(), 'Browser Application')
  await portal.getByText('API scope', { exact: true }).click()
  await setArcoCheckbox(portal.getByRole('checkbox', { name: /^Browser Echo / }))
  const app = await (
    await submit(portal, '/manage/portal/applications', 'Save application', 201)
  ).json()
  await row(portal, 'Browser Application')
  await button(portal, `Application credentials for Browser Application (${app.id})`)
  const credential = await (
    await submit(portal, '/auth/apps/' + app.id + '/credentials', 'Generate credential', 201)
  ).json()
  await portal.getByText(credential.app_secret, { exact: true }).waitFor()
  await button(portal, 'Hide saved secret')
  await portal.getByText(credential.app_secret, { exact: true }).waitFor({ state: 'detached' })
  await locator(portal.getByRole('dialog'), 'button', 'Close').click()
  await (await row(portal, 'Browser Application'))
    .getByRole('button', { name: `Edit application Browser Application (${app.id})`, exact: true })
    .click()
  const portalApplication = portal.getByRole('dialog', { name: 'Edit application', exact: true })
  await portalApplication.getByText('Credentials', { exact: true }).click()
  await portalApplication.getByRole('button', { name: 'Application credentials' }).click()
  const nestedCredentials = portal.getByRole('dialog', {
    name: 'Application credentials',
    exact: true,
  })
  await nestedCredentials.waitFor()
  await portalApplication.waitFor({ state: 'hidden' })
  assert.equal(await portal.getByRole('dialog').count(), 1)
  await portal.keyboard.press('Shift+Tab')
  assert.equal(await nestedCredentials.evaluate((el) => el.contains(document.activeElement)), true)
  await locator(nestedCredentials, 'button', 'Close').click()
  await nestedCredentials.waitFor({ state: 'detached' })
  await portalApplication.waitFor({ state: 'visible' })
  await portal.waitForFunction(
    () =>
      document.activeElement?.matches('button') &&
      document.activeElement.textContent?.trim() === 'Application credentials',
  )
  assert.equal(
    await portalApplication
      .getByRole('button', { name: 'Application credentials' })
      .evaluate((el) => el === document.activeElement),
    true,
  )
  await locator(portalApplication, 'button', 'Cancel').click()

  await link(admin, 'Applications')
  await (await row(admin, 'Browser Application'))
    .getByRole('button', { name: `Edit application Browser Application (${app.id})`, exact: true })
    .click()
  const adminApplication = admin.getByRole('dialog', { name: 'Edit application', exact: true })
  await adminApplication.getByRole('textbox', { name: 'Name', exact: true }).fill('Unsaved change')
  admin.once('dialog', (dialog) => dialog.dismiss())
  await locator(adminApplication, 'button', 'Cancel').click()
  assert.equal(
    await adminApplication.getByRole('textbox', { name: 'Name', exact: true }).inputValue(),
    'Unsaved change',
  )
  admin.once('dialog', (dialog) => dialog.accept())
  await locator(adminApplication, 'button', 'Cancel').click()
  await adminApplication.waitFor({ state: 'detached' })

  await link(portal, 'API documentation')
  await locator(portal, 'heading', 'Browser Echo').waitFor()
  await portal.waitForURL((url) => url.hash.startsWith('#catalog?api='))
  const catalogLink = portal.url()
  await portal.reload()
  await locator(portal, 'heading', 'Browser Echo').waitFor()
  assert.equal(portal.url(), catalogLink)
  const sharedCatalogTab = await browser.newPage({ locale: 'en-US' })
  try {
    await sharedCatalogTab.goto(catalogLink)
    await sharedCatalogTab.getByLabel('Email', { exact: true }).fill(developer)
    await sharedCatalogTab.getByLabel('Password', { exact: true }).fill(developerPassword)
    await button(sharedCatalogTab, 'Sign in')
    await locator(sharedCatalogTab, 'heading', 'Browser Echo').waitFor()
    assert.equal(new URL(sharedCatalogTab.url()).hash, new URL(catalogLink).hash)
  } finally {
    await sharedCatalogTab.close()
  }
  const download = portal.waitForEvent('download')
  await link(portal, 'Download OpenAPI')
  const file = await download
  const specification = JSON.parse(await readFile(await file.path(), 'utf8'))
  assert.ok(specification.paths['/api/v1/browser/{segment}'].post)
  await portal.getByText('Call this operation', { exact: true }).click()
  await portal
    .locator('pre')
    .filter({ hasText: 'curl --request' })
    .filter({ hasText: 'Authorization: Bearer $ACCESS_TOKEN' })
    .waitFor()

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
  acceptDebugConfirmations(portal, errors)
  await button(portal, 'Open debugger')
  assert.match(new URL(portal.url()).hash, /^#debug\?api=.+/)
  const debuggerLink = portal.url()
  const sharedLinkTab = await browser.newPage({ locale: 'en-US' })
  try {
    await sharedLinkTab.goto(debuggerLink)
    await sharedLinkTab.getByLabel('Email', { exact: true }).fill(developer)
    await sharedLinkTab.getByLabel('Password', { exact: true }).fill(developerPassword)
    await button(sharedLinkTab, 'Sign in')
    await sharedLinkTab
      .locator('.endpoint-preview')
      .getByText('/api/v1/browser/{segment}')
      .waitFor()
    assert.equal(new URL(sharedLinkTab.url()).hash, new URL(debuggerLink).hash)
  } finally {
    await sharedLinkTab.close()
  }
  await portal.reload()
  await portal.locator('.endpoint-preview').getByText('/api/v1/browser/{segment}').waitFor()
  await portal.goBack()
  await portal.getByText('Call this operation', { exact: true }).waitFor()
  await portal.goForward()
  await portal.locator('.endpoint-preview').getByText('/api/v1/browser/{segment}').waitFor()
  assert.equal(portal.url(), debuggerLink)
  assert.match(
    await portal.getByLabel('API', { exact: true }).first().textContent(),
    /POST\s+\/api\/v1\/browser\/\{segment\}/,
  )
  await portal.locator('.endpoint-preview').getByText('/api/v1/browser/{segment}').waitFor()
  await button(portal, 'Send request')
  await portal.getByLabel('Bearer token', { exact: true }).waitFor({ state: 'visible' })
  assert.equal(await portal.getByText('No response yet', { exact: true }).count(), 0)
  await portal.getByLabel('Bearer token', { exact: true }).fill(token)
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

  // Moving an API between business modules must preserve explicit grants.
  await admin.evaluate(
    async ({ owner, api }) => {
      const get = async (path) => {
        const r = await fetch('/manage/admin/' + path, { credentials: 'same-origin' })
        if (!r.ok) throw new Error(await r.text())
        return r.json()
      }
      const before = (await get('developers/' + owner)).api_ids
      const g = await fetch('/manage/admin/groups', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: 'Moved Browser Module', description: '' }),
      })
      if (g.status !== 201) throw new Error(await g.text())
      const group = await g.json()
      const current = (await get('apis')).find((row) => row.id === api)
      const keys = [
        'name',
        'description',
        'group_id',
        'upstream_id',
        'upstream_revision',
        'method',
        'path',
        'upstream_method',
        'upstream_path',
        'timeout_ms',
        'rate_per_minute',
        'public_request',
        'upstream_request',
        'bindings',
        'public_response',
        'outcome',
        'stream_policy',
        'governance',
        'call_policy',
        'generation',
      ]
      const body = Object.fromEntries(
        keys.filter((k) => current[k] !== undefined).map((k) => [k, current[k]]),
      )
      body.group_id = group.id
      const changed = await fetch('/manage/admin/apis/' + api, {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      if (!changed.ok) throw new Error(await changed.text())
      const after = (await get('developers/' + owner)).api_ids
      if (JSON.stringify([...before].sort()) !== JSON.stringify([...after].sort()))
        throw new Error('Moving groups changed grants')
    },
    { owner: developerAccount.id, api: created.id },
  )
  await submit(portal, '/api/v1/browser/browser', 'Send request')
  // A finite upstream waits for acknowledgement after its first event.
  // Seeing that event in the real portal before Stop proves incremental rendering.
  const finite = await admin.evaluate(
    async ({ base, owner }) => {
      const send = async (path, body, status = 200, method = 'POST') => {
        const r = await fetch('/manage/admin/' + path, {
          method,
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        })
        if (r.status !== status) throw new Error(path + ': ' + r.status + ' ' + (await r.text()))
        return r.status === 204 ? undefined : r.json()
      }
      const schema = {
        type: 'object',
        properties: { text: { type: 'string' } },
        required: ['text'],
      }
      const api = await send(
        'apis',
        {
          name: 'Browser Finite',
          group_id: base.group_id,
          upstream_id: base.upstream_id,
          upstream_revision: base.upstream_revision,
          method: 'POST',
          path: '/api/v1/browser-stream/finite',
          upstream_method: 'POST',
          upstream_path: '/sse/finite',
          timeout_ms: 3000,
          rate_per_minute: 60,
          public_request: { format: 'none' },
          upstream_request: { format: 'none' },
          bindings: [],
          public_response: {
            mode: 'events',
            format: 'sse',
            status: 200,
            events: {
              delta: {
                from: 'token',
                schema,
                mapping: { properties: { text: { from: 'content' } } },
              },
              done: {
                from: 'finish',
                schema,
                mapping: { properties: { text: { from: 'content' } } },
              },
            },
          },
          outcome: { success_statuses: [200], errors: [] },
          stream_policy: {
            kind: 'finite',
            completion_event: 'done',
            resume: 'none',
            error_event: 'stream_error',
            first_event_timeout_ms: 10000,
            idle_timeout_ms: 45000,
            heartbeat_interval_ms: 1000,
            max_duration_ms: 120000,
            max_event_bytes: 4096,
            max_events: 1000,
            max_bytes: 1048576,
          },
        },
        201,
      )
      const plan = await send('publish/plan', { api_ids: [api.id] }, 201)
      const test = await send('change-sets/' + plan.id + '/test', {
        api_id: api.id,
        input: { path: {}, query: {}, headers: {} },
        fixture: {
          status: 200,
          events: [
            { event: 'token', data: { content: 'first' } },
            { event: 'finish', data: { content: 'complete' } },
          ],
        },
        expected: {
          status: 200,
          code: 'OK',
          data: {
            events: [
              { event: 'delta', data: { text: 'first' } },
              { event: 'done', data: { text: 'complete' } },
            ],
          },
        },
        expected_upstream: { path: {}, query: {}, headers: {}, has_body: false },
      })
      if (!test.passed) throw new Error(JSON.stringify(test))
      const review = await send(
        'change-sets/' + plan.id + '/review',
        { revision: plan.revision },
        201,
      )
      const release = await send('change-sets/' + plan.id + '/publish', {
        revision: review.revision,
        note: 'Browser portal stream',
      })
      const ownerResponse = await fetch('/manage/admin/developers/' + owner, {
        credentials: 'same-origin',
      })
      const originalGrants = (await ownerResponse.json()).api_ids
      if (originalGrants.includes(api.id)) throw new Error('New API inherited a group grant')
      const grants = await send(
        'developers/' + owner + '/apis/preview',
        { api_ids: [...originalGrants, api.id] },
        201,
      )
      await send(
        'developers/' + owner + '/apis',
        Object.fromEntries(
          ['api_ids', 'generation', 'revision', 'expires_at'].map((k) => [k, grants[k]]),
        ),
        204,
        'PUT',
      )
      return { api, release, original_grants: originalGrants }
    },
    { base: created, owner: developerAccount.id },
  )
  await admin.waitForFunction(
    async (id) => {
      const r = await fetch('/manage/admin/gateway-status', { credentials: 'same-origin' })
      return r.ok && (await r.json()).release_id === id
    },
    finite.release.version_id,
    { timeout: 15000 },
  )
  await portal.evaluate(
    async ({ app, ids }) => {
      const r = await fetch('/manage/portal/applications/' + app.id, {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: app.name,
          description: app.description,
          ip_allowlist: app.ip_allowlist,
          api_ids: ids,
        }),
      })
      if (!r.ok) throw new Error(await r.text())
    },
    { app, ids: [created.id, finite.api.id] },
  )
  await link(portal, 'My Applications')
  await link(portal, 'API documentation')
  await portal.locator('.catalog-menu-item').filter({ hasText: 'Browser Finite' }).click()
  await button(portal, 'Open debugger')
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(token)
  await button(portal, 'Send request')
  await portal.locator('.debug-response pre').filter({ hasText: 'first' }).waitFor()
  assert.ok(!(await portal.locator('.debug-response pre').textContent()).includes('complete'))
  assert.ok(!(await portal.locator('.debug-response pre').textContent()).includes('must-not-leak'))
  await button(portal, 'Stop')
  await portal.getByText('Stopped', { exact: false }).waitFor()
  await admin.evaluate(
    async ({ owner, api_ids }) => {
      const endpoint = '/manage/admin/developers/' + owner + '/apis'
      const p = await fetch(endpoint + '/preview', {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ api_ids }),
      })
      if (p.status !== 201) throw new Error(await p.text())
      const preview = await p.json()
      const r = await fetch(endpoint, {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(
          Object.fromEntries(
            ['api_ids', 'generation', 'revision', 'expires_at'].map((k) => [k, preview[k]]),
          ),
        ),
      })
      if (r.status !== 204) throw new Error(await r.text())
    },
    { owner: developerAccount.id, api_ids: finite.original_grants },
  )
  await link(portal, 'My Applications')
  await link(portal, 'API documentation')
  await button(portal, 'Open debugger')
  await portal.getByText('Authentication', { exact: true }).click()
  await portal.getByLabel('Bearer token', { exact: true }).fill(token)
  await portal.getByText('Parameters', { exact: true }).click()
  await portal.getByLabel('Path parameter segment').fill('browser')
  await portal.getByLabel('Query parameters').fill('in=portal')
  await portal.getByText('Body', { exact: true }).click()
  await portal.getByLabel('JSON body').fill('{"input":12}')

  await link(admin, 'Audit log')
  const auditRow = admin.getByRole('row').nth(1)
  const auditActor = await auditRow.locator('td').nth(1).locator('strong').innerText()
  assert.ok(auditActor.trim(), 'Expected an audit actor')
  await auditRow.getByRole('button', { name: 'View details' }).click()
  const auditDetails = admin.locator('.arco-drawer').filter({ hasText: 'Audit event details' })
  await auditDetails.waitFor({ state: 'visible' })
  assert.ok((await auditDetails.innerText()).includes(auditActor))
  assert.equal(await auditDetails.getByRole('button', { name: 'Close', exact: true }).count(), 1)
  await admin.keyboard.press('Shift+Tab')
  assert.equal(
    await auditDetails
      .getByRole('button', { name: 'Close', exact: true })
      .evaluate((el) => el === document.activeElement),
    true,
  )
  await auditDetails.getByRole('button', { name: 'Close' }).click()
  await auditDetails.waitFor({ state: 'hidden' })
  assert.equal(
    await auditRow
      .getByRole('button', { name: 'View details' })
      .evaluate((el) => el === document.activeElement),
    true,
  )

  await link(admin, 'Upstreams')
  await (await row(admin, 'Browser Fixture')).getByRole('button', { name: 'Manage' }).click()
  await (await row(admin, 'Browser Echo')).getByText('Published', { exact: true }).waitFor()
  await button(admin, 'Edit draft')
  await admin.getByLabel('Service address', { exact: true }).fill('http://fixture-secondary:8080')
  await admin.getByText('Advanced settings', { exact: true }).click()
  await admin.getByLabel('Allowed CIDRs').fill(settings.FIXTURE_SECONDARY_IP + '/32')
  await submit(admin, '/manage/admin/upstreams/' + upstream.id, 'Save draft')
  await link(admin, 'APIs')
  await (await row(admin, 'Browser Echo')).getByRole('button', { name: /^Test API / }).click()
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Invoke the registered upstream' })
    .last()
    .click()
  await admin.getByLabel('Upstream test target', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Current upstream working draft' })
    .last()
    .click()
  await admin.getByLabel('Public input (JSON)', { exact: true }).fill(
    JSON.stringify({
      path: { segment: 'browser' },
      query: { in: 'portal' },
      body: { input: 12 },
    }),
  )
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Confirm the configured upstream/ }))
  const draftTargetTest = await (
    await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Send live request')
  ).json()
  assert.equal(draftTargetTest.target.kind, 'draft')
  assert.equal(draftTargetTest.evidence.upstream_target, 'draft')
  await admin
    .getByText('This test used an upstream draft. It does not certify the published target.', {
      exact: true,
    })
    .waitFor()
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to APIs')
  await link(admin, 'Upstreams')
  await (await row(admin, 'Browser Fixture')).getByRole('button', { name: /^Manage / }).click()

  await submit(admin, '/manage/admin/upstreams/' + upstream.id + '/test', 'Test connection')
  await admin.getByText('Connection succeeded', { exact: true }).waitFor()
  await locator(admin.getByRole('dialog'), 'button', 'Close').click()
  await publishUpstream(upstream.id, 'Change browser upstream address')
  await link(admin, 'APIs')
  await (await row(admin, 'Browser Echo')).getByRole('button', { name: /^Edit / }).click()
  await admin.getByLabel('Pinned upstream revision', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Current published revision' })
    .last()
    .click()
  const rebound = await (
    await submit(admin, '/manage/admin/apis/' + created.id, 'Save draft')
  ).json()
  assert.notEqual(rebound.upstream_revision, created.upstream_revision)
  await (await row(admin, 'Browser Echo')).getByRole('button', { name: /^Test API / }).click()
  await admin.getByLabel('Test mode', { exact: true }).first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: 'Invoke the registered upstream' })
    .last()
    .click()
  await admin.getByLabel('Public input (JSON)', { exact: true }).fill(
    JSON.stringify({
      path: { segment: 'browser' },
      query: { in: 'portal' },
      body: { input: 12 },
    }),
  )
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /Confirm the configured upstream/ }))
  const reboundTest = await (
    await submit(admin, '/manage/admin/apis/' + created.id + '/test', 'Send live request')
  ).json()
  assert.equal(reboundTest.target.kind, 'published')
  assert.equal(reboundTest.target.revision, rebound.upstream_revision)
  admin.once('dialog', (dialog) => dialog.accept())
  await button(admin, 'Back to APIs')
  await link(admin, 'Upstreams')
  await (await row(admin, 'Browser Fixture')).getByRole('button', { name: /^Manage / }).click()

  await activateSigningKey(upstream)
  await submit(portal, '/api/v1/browser/browser', 'Send request')
  await button(admin, 'Roll back upstream')
  await admin.getByLabel('Previous release').first().click()
  await admin
    .locator('.arco-select-option:visible')
    .filter({ hasText: new RegExp('^#' + originalUpstreamRelease.version_id + ' ·') })
    .last()
    .click()
  const rollback = await submit(
    admin,
    '/manage/admin/upstreams/' + upstream.id + '/rollback',
    'Confirm rollback',
  )
  await waitForGateway(await rollback.json())
  await submit(portal, '/api/v1/browser/browser', 'Send request')

  await link(admin, 'Developers')
  await (await row(admin, 'Browser Developer'))
    .getByRole('button', { name: 'Manage developer' })
    .click()
  await button(admin, 'Edit API grants')
  await setArcoCheckbox(admin.getByRole('checkbox', { name: /^Browser Echo / }), false)
  await admin.getByRole('dialog').getByText('Browser Application', { exact: true }).waitFor()
  await submit(admin, grantPath + '/preview', 'Preview changes', 201)
  await submit(admin, grantPath, 'Save grants', 204)
  await submit(portal, '/api/v1/browser/browser', 'Send request', 403)
  await portal.getByText('HTTP 403', { exact: true }).waitFor()
  await portal.getByText('Authentication', { exact: true }).click()
  await button(portal, 'Clear token')
  assert.equal(await portal.getByLabel('Bearer token', { exact: true }).inputValue(), '')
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
  assert.equal(
    await portal
      .getByRole('button', { name: 'Close navigation' })
      .evaluate((el) => el === document.activeElement),
    true,
  )
  await portal.keyboard.press('Shift+Tab')
  assert.equal(
    await portal.evaluate(() =>
      document.querySelector('.sidebar')?.contains(document.activeElement),
    ),
    true,
  )
  await portal.keyboard.press('Escape')
  assert.equal(
    await portal
      .getByRole('button', { name: 'Open navigation' })
      .evaluate((el) => el === document.activeElement),
    true,
  )
  await button(portal, 'Open navigation')
  await link(portal, 'Getting started')
  await locator(portal, 'heading', 'Getting started').waitFor()
  assert.equal(
    await portal.evaluate(() => document.activeElement === document.querySelector('main')),
    true,
  )
  await portal
    .locator('.guide pre')
    .first()
    .getByText(settings.AUTH_ISSUER + '/oauth/token')
    .waitFor()
  assert.ok(
    (await portal.locator('.guide pre').first().textContent()).includes('curl --user "$APP_KEY"'),
  )
  await portal.route('**/.well-known/openid-configuration', (route) =>
    route.fulfill({
      status: 503,
      contentType: 'application/json',
      body: '{"message":"Unavailable"}',
    }),
  )
  await button(portal, 'Refresh')
  await portal.getByRole('alert').waitFor()
  await portal.locator('.guide').waitFor()
  await portal
    .getByText('Refresh to get the current token endpoint before using this command.')
    .waitFor()
  assert.equal(await portal.locator('.guide pre').filter({ hasText: '/oauth/token' }).count(), 0)
  await portal.unroute('**/.well-known/openid-configuration')
  await button(portal, 'Refresh')
  await portal
    .locator('.guide pre')
    .first()
    .getByText(settings.AUTH_ISSUER + '/oauth/token')
    .waitFor()
  await checkM7(admin)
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
  await checkFormatChanges(browser, consoleOrigin)
  await checkPortalCredentials(browser, portalOrigin)
  await checkPortalApplicationScope(browser, portalOrigin)
  await checkTemporaryLogin(browser, consoleOrigin)
  await checkTemporaryRecovery(browser, consoleOrigin)
  await checkAccountRecovery(browser, consoleOrigin, portalOrigin)
  await checkAccountMenu(browser, consoleOrigin, portalOrigin)
  await checkSettingsAccountDraft(browser, consoleOrigin)
  await checkAdminDrafts(browser, consoleOrigin)
  await checkPortalDebugDrafts(browser, portalOrigin)
  await checkPortalDebugTaskContext(browser, portalOrigin)
  await checkBundleDrafts(browser, consoleOrigin)
  await checkSharedUI(browser, consoleOrigin)
  await checkSettingsDraft(browser, consoleOrigin)
  await checkWebhookDraft(browser, consoleOrigin)
  await checkCallLogs(browser, consoleOrigin, portalOrigin)
  await checkCatalogLinks(browser, portalOrigin)
  await checkPortalOnboarding(browser, portalOrigin)
  await checkNativeTable(browser, consoleOrigin)
  await checkValidationContrast(browser, consoleOrigin)
  await checkSecretInputs(browser, consoleOrigin, portalOrigin)
  await checkSigningSecret(browser, consoleOrigin)
  await checkConsoleSecretRecovery(browser, consoleOrigin)
  await checkRegistrationRecovery(browser, consoleOrigin)
  await checkRowActions(browser, consoleOrigin, portalOrigin)
  await checkDataTable(browser, consoleOrigin)
  await checkReducedMotion(browser, consoleOrigin)
  await checkResponsiveContent(browser, consoleOrigin, portalOrigin)
  await checkWebhookToggle(browser, consoleOrigin)
  await checkHiddenDrawerFocus(browser, consoleOrigin)
  await checkNestedSecretFocus(browser, portalOrigin)
  await checkResponsiveHeader(browser, consoleOrigin, portalOrigin)
  await checkConsumerVersionGuard(browser, consoleOrigin)
  await checkContentContrast(browser, consoleOrigin)
  await checkResourceRowActions(browser, consoleOrigin)
  await checkSettingsResponsive(browser, consoleOrigin)
  await checkCollapsedNavigation(browser, consoleOrigin, portalOrigin)
  await checkProjectionChange(browser, consoleOrigin)
  await checkAPISelection(browser, consoleOrigin)
  await checkCatalogLongContent(browser, portalOrigin)
  await checkLogRowAccess(browser, consoleOrigin, portalOrigin)
  await checkRequestParameterGuard(browser, consoleOrigin)
  await checkAPITableScroll(browser, consoleOrigin)
  await checkAPISelectionIdentities(browser, portalOrigin)
  await checkExpressionInputGuard(browser, consoleOrigin)
  await checkPortalCreatedOverflow(browser, portalOrigin)
  await checkNestedTableScroll(browser, consoleOrigin, portalOrigin)
  await checkPageTitles(browser, consoleOrigin, portalOrigin)
  await checkSchemaPropertyGuard(browser, consoleOrigin)
  await checkRequestParameterAccess(browser, consoleOrigin)
  await checkUpstreamLongContent(browser, consoleOrigin)
  await checkGroupsRefresh(browser, consoleOrigin)
  await checkConsoleRefreshGuards(browser, consoleOrigin)
  await checkPortalReadonlyRefresh(browser, portalOrigin)
  await checkConsoleReadonlyRefresh(browser, consoleOrigin)
  await checkPortalRefresh(browser, portalOrigin)
  await checkSettingsRefresh(browser, consoleOrigin)
  await checkDeveloperRefresh(browser, consoleOrigin)
  await checkConsoleAccessRefresh(browser, consoleOrigin)
  await checkVersionsRefresh(browser, consoleOrigin)
  await checkBundlesRefresh(browser, consoleOrigin)
  await checkAPIRefresh(browser, consoleOrigin)
  await checkUpstreamWebhookRefresh(browser, consoleOrigin)
  await checkPortalAccessLoss(browser, portalOrigin)
  await checkUpstreamPendingSecret(browser, consoleOrigin)
  await checkCallLogsAccess(browser, consoleOrigin, portalOrigin)
  await checkCredentialChildAccess(browser, consoleOrigin, portalOrigin)
  await checkPortalScopeRefresh(browser, portalOrigin)
  await checkConsoleDialogAccess(browser, consoleOrigin)
  await checkProfileRefresh(browser, consoleOrigin)
  await checkWebhookHistoryRefresh(browser, consoleOrigin)
  await checkUpstreamReleaseRefresh(browser, consoleOrigin)
  await checkUpstreamAccessRetry(browser, consoleOrigin)
  await checkUpstreamCredentialTransitions(browser, consoleOrigin)
  await checkPageRefreshNotice(browser, consoleOrigin, portalOrigin)
  await checkSourceChange(browser, consoleOrigin)
  assert.deepEqual(errors, [])
  console.log(
    'PASS Chromium console and portal: administrator setup, live settings, private upstream, structured API, simulation and live test, import field selection, release diff, direct grants, scoped application, mapped request, address change, key rotation, rollback, revocation, account editing and mobile navigation',
  )
} catch (error) {
  await admin.screenshot({ path: '.local/browser-failure-admin.png' }).catch(() => {})
  const controls = await admin
    .evaluate(() =>
      [...document.querySelectorAll('.arco-select,.arco-select-option')].map((el) => ({
        text: el.textContent,
        tag: el.tagName,
        parentLabel: el.closest('label')?.textContent,
        rect: el.getBoundingClientRect().toJSON(),
        display: getComputedStyle(el).display,
        visibility: getComputedStyle(el).visibility,
      })),
    )
    .catch(() => [])
  await writeFile('.local/browser-failure-controls.json', JSON.stringify(controls, null, 2)).catch(
    () => {},
  )
  console.error(progress.slice(-16).join('\n'))
  throw error
} finally {
  await browser.close()
}
