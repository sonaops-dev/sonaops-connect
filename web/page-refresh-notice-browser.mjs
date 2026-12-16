import assert from 'node:assert/strict'

// Arrange a background failure through the public page control. Recovery itself
// uses real pointer and keyboard input on the accessible dialog control.
async function backgroundRefresh(page, confirmDraft = false) {
  if (confirmDraft) page.once('dialog', (dialog) => dialog.accept())
  await page
    .getByRole('button', { name: 'Refresh', exact: true })
    .evaluate((button) => button.click())
}

export async function checkPageRefreshNotice(browser, consoleOrigin, portalOrigin) {
  for (const kind of ['groups', 'applications', 'schemas', 'upstreams', 'portal']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let status = 200
    let writes = 0
    let listRequests = 0
    const rows = {
      groups: [{ id: 'group-1', key: 'orders', name: 'Orders', description: '' }],
      applications: [
        {
          id: 'record-1',
          name: 'Example app',
          developer_id: 'developer',
          description: '',
          enabled: true,
          ip_allowlist: [],
        },
      ],
      schemas: [
        {
          id: 'record-1',
          name: 'Example schema',
          key: 'example',
          description: '',
          generation: 1,
          definition: { type: 'string' },
        },
      ],
      upstreams: [
        {
          id: 'up1',
          identifier: 'origin',
          name: 'Origin',
          host: 'example.test',
          port: 443,
          scheme: 'https',
          enabled: true,
          published: false,
          published_config: null,
          caller_identity: { type: 'signed_jwt' },
          authentication: { type: 'none' },
          referenced_apis: [],
          has_active_credential: false,
          allow_cidrs: [],
        },
      ],
      portal: [
        {
          id: 'app-1',
          developer_id: 'dev',
          name: 'Example app',
          description: '',
          enabled: true,
          api_ids: [],
          ip_allowlist: [],
          created_at: '2025-01-01T00:00:00Z',
        },
      ],
    }
    const listPath = kind === 'portal' ? '/manage/portal/applications' : '/manage/admin/' + kind
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: {
              id: 'dev',
              role: kind === 'portal' ? 'developer' : 'admin',
              email: 'test@example.test',
            },
          })
        if (path === listPath && req.method() === 'GET') {
          listRequests++
          return status === 200
            ? route.fulfill({ json: rows[kind] })
            : route.fulfill({ status, json: { message: 'Unavailable' } })
        }
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        if (req.method() !== 'GET') writes++
        return route.fulfill({ json: [] })
      })
      await page.goto(
        (kind === 'portal' ? portalOrigin : consoleOrigin) +
          '/#' +
          (kind === 'portal' ? 'applications' : kind),
      )
      let dialog
      if (kind === 'groups') {
        await page.getByRole('button', { name: 'Edit', exact: true }).click()
        dialog = page.getByRole('dialog', { name: 'Edit API group', exact: true })
      } else if (kind === 'applications' || kind === 'schemas') {
        await page
          .getByRole('button', {
            name: kind === 'schemas' ? 'Inspect / edit' : 'Edit',
            exact: true,
          })
          .first()
          .click()
        dialog = page.getByRole('dialog', {
          name: kind === 'schemas' ? 'Shared schema' : 'Edit application',
          exact: true,
        })
      } else if (kind === 'upstreams') {
        await page.getByRole('button', { name: 'Manage', exact: true }).click()
        await page.getByRole('button', { name: 'Edit draft', exact: true }).click()
        dialog = page.getByRole('dialog', { name: 'Edit upstream draft', exact: true })
      } else {
        await page
          .getByRole('button', { name: 'Edit application Example app (app-1)', exact: true })
          .click()
        dialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
      }
      const input = dialog.getByLabel(
        kind === 'portal' ? 'Application name' : kind === 'upstreams' ? 'Upstream name' : 'Name',
        {
          exact: true,
        },
      )
      await input.fill('Keep my draft')
      status = 503
      await backgroundRefresh(page, kind === 'upstreams')
      const retry = dialog.getByRole('button', { name: 'Refresh page data', exact: true })
      await retry.waitFor()
      const count = listRequests
      const failed = page.waitForResponse(
        (response) => new URL(response.url()).pathname === listPath && response.status() === 503,
      )
      await retry.click()
      await failed
      await page.waitForFunction(() =>
        [...document.querySelectorAll('button')].some(
          (button) =>
            button.textContent?.trim() === 'Refresh page data' &&
            button.getAttribute('aria-disabled') === 'false',
        ),
      )
      assert.ok(listRequests > count)
      assert.equal(await input.inputValue(), 'Keep my draft')
      assert.equal(writes, 0)
      status = 200
      await retry.focus()
      await page.keyboard.press('Enter')
      await retry.waitFor({ state: 'detached' })
      assert.equal(await input.inputValue(), 'Keep my draft')
      assert.equal(writes, 0)
    } finally {
      await page.context().close()
    }
  }
  await checkIssuedSecretRefresh(browser, consoleOrigin)
  await checkDeveloperRefreshNotice(browser, consoleOrigin)
  console.log(
    'PASS modal and drawer refresh controls preserve drafts and accept pointer and keyboard',
  )
}

async function checkDeveloperRefreshNotice(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let parentStatus = 200
  let details = 0
  let parents = 0
  const developer = {
    id: 'dev1',
    name: 'Example',
    kind: 'individual',
    note: '',
    contact: '',
    phone: '',
    email: 'person@example.test',
    api_ids: [],
    applications: [],
    application_count: 0,
    enabled: true,
    account_enabled: true,
    must_change_password: false,
    created_at: '2025-01-01T00:00:00Z',
    grant_generation: 1,
  }
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/developers') {
        parents++
        return parentStatus === 200
          ? route.fulfill({ json: [developer] })
          : route.fulfill({ status: parentStatus, json: { message: 'Unavailable' } })
      }
      if (path === '/manage/admin/developers/dev1') {
        details++
        return route.fulfill({ json: developer })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#developers')
    await page.getByRole('button', { name: /Manage developer Example/ }).click()
    await page.getByRole('button', { name: 'Edit developer', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Edit developer', exact: true })
    await dialog.getByLabel('Name', { exact: true }).fill('Saved locally')
    parentStatus = 503
    await backgroundRefresh(page)
    const retry = dialog.getByRole('button', { name: 'Refresh page data', exact: true })
    await retry.waitFor()
    await page.waitForFunction(() =>
      [...document.querySelectorAll('button')].some(
        (button) =>
          button.textContent?.trim() === 'Refresh page data' &&
          button.getAttribute('aria-disabled') === 'false',
      ),
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Save developer', exact: true }).isDisabled(),
      true,
    )
    const oldParents = parents
    const oldDetails = details
    parentStatus = 200
    await retry.click()
    await retry.waitFor({ state: 'detached' })
    assert.ok(parents > oldParents && details > oldDetails)
    assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Saved locally')
    assert.equal(
      await dialog.getByRole('button', { name: 'Save developer', exact: true }).isDisabled(),
      false,
    )
  } finally {
    await page.context().close()
  }
}

async function checkIssuedSecretRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: {
        writeText: async (value) => {
          window.__copiedTestValue = value
        },
      },
    })
  })
  let status = 200
  let writes = 0
  const upstream = {
    id: 'up1',
    identifier: 'origin',
    name: 'Origin',
    host: 'example.test',
    port: 443,
    scheme: 'https',
    enabled: true,
    published: false,
    published_config: null,
    caller_identity: { type: 'signed_jwt' },
    authentication: { type: 'none' },
    referenced_apis: [],
    has_active_credential: false,
    allow_cidrs: [],
  }
  try {
    await page.route('**/manage/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/upstreams/up1/credentials' && req.method() === 'POST') {
        writes++
        upstream.pending_credential_id = 'new-key'
        status = 503
        return route.fulfill({ json: { id: 'new-key', secret: 'example-secret' } })
      }
      if (path === '/manage/admin/upstreams')
        return status === 200
          ? route.fulfill({ json: [upstream] })
          : route.fulfill({ status, json: { message: 'Unavailable' } })
      if (path.endsWith('/gateway-status'))
        return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: 'Manage', exact: true }).click()
    await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
    await dialog.getByRole('button', { name: 'Generate signing key', exact: true }).click()
    await dialog.getByText('example-secret', { exact: true }).waitFor()
    const retry = dialog.getByRole('button', { name: 'Refresh page data', exact: true })
    await retry.waitFor()
    status = 403
    let response = page.waitForResponse(
      (result) =>
        new URL(result.url()).pathname === '/manage/admin/upstreams' && result.status() === 403,
    )
    await retry.click()
    await response
    await dialog.getByText('example-secret', { exact: true }).waitFor()
    await dialog.getByRole('button', { name: /copy signing secret/i }).click()
    assert.equal(await page.evaluate(() => window.__copiedTestValue), 'example-secret')
    status = 503
    response = page.waitForResponse(
      (result) =>
        new URL(result.url()).pathname === '/manage/admin/upstreams' && result.status() === 503,
    )
    await retry.click()
    await response
    await dialog.getByText('example-secret', { exact: true }).waitFor()
    await page.waitForFunction(() =>
      [...document.querySelectorAll('button')].some(
        (button) =>
          button.textContent?.trim() === 'Refresh page data' &&
          button.getAttribute('aria-disabled') === 'false',
      ),
    )
    status = 200
    await retry.focus()
    await page.keyboard.press('Enter')
    await retry.waitFor({ state: 'detached' })
    await dialog.getByText('example-secret', { exact: true }).waitFor()
    assert.equal(writes, 1)
    await dialog.getByRole('button', { name: 'Close', exact: true }).click()
    await page
      .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
      .getByRole('button', { name: 'Continue', exact: true })
      .click()
  } finally {
    await page.context().close()
  }
}
