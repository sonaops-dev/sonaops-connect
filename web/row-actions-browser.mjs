import assert from 'node:assert/strict'

export async function checkRowActions(browser, consoleOrigin, portalOrigin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const app = (id) => ({
    id,
    developer_id: 'dev',
    name: 'Same name',
    enabled: true,
    api_ids: [],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  })
  const developer = (id, email) => ({
    id,
    email,
    name: 'Same name',
    kind: 'individual',
    note: '',
    contact: '',
    phone: '',
    api_ids: [],
    applications: [],
    application_count: 0,
    enabled: true,
    account_enabled: true,
    must_change_password: false,
    created_at: '2025-01-01T00:00:00Z',
  })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'developer', email: 'dev@example.test' } })
      if (path === '/manage/portal/applications')
        return route.fulfill({ json: [app('app-1'), app('app-2')] })
      return route.fulfill({ json: [] })
    })
    await page.route('**/auth/apps/**', (route) => route.fulfill({ json: [] }))
    await page.goto(portalOrigin + '/#applications')
    await page
      .getByRole('button', { name: 'Application credentials for Same name (app-1)', exact: true })
      .waitFor()
    await page
      .getByRole('button', { name: 'Application credentials for Same name (app-2)', exact: true })
      .waitFor()
    await page
      .getByRole('button', { name: 'Edit application Same name (app-2)', exact: true })
      .click()
    const appDialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
    assert.equal(
      await appDialog.getByLabel('Application name', { exact: true }).inputValue(),
      'Same name',
    )
    await appDialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    const credentialsRequest = page.waitForResponse(
      (response) => new URL(response.url()).pathname === '/auth/apps/app-2/credentials',
    )
    await page
      .getByRole('button', { name: 'Application credentials for Same name (app-2)', exact: true })
      .click()
    assert.equal((await credentialsRequest).status(), 200)
  } finally {
    await page.context().close()
  }
  const consolePage = await browser.newPage({ locale: 'en-US' })
  consolePage.setDefaultTimeout(10000)
  try {
    await consolePage.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/developers')
        return route.fulfill({
          json: [developer('dev-1', 'one@example.test'), developer('dev-2', 'two@example.test')],
        })
      if (path === '/manage/admin/developers/dev-2')
        return route.fulfill({ json: developer('dev-2', 'two@example.test') })
      return route.fulfill({ json: [] })
    })
    await consolePage.goto(consoleOrigin + '/#developers')
    await consolePage
      .getByRole('button', { name: 'Manage developer Same name (one@example.test)', exact: true })
      .waitFor()
    await consolePage
      .getByRole('button', { name: 'Manage developer Same name (two@example.test)', exact: true })
      .click()
    await consolePage.getByText('two@example.test', { exact: true }).waitFor()
  } finally {
    await consolePage.context().close()
  }
  console.log('PASS row actions identify their target when names are duplicated')
}
