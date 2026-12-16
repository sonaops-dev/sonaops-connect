import assert from 'node:assert/strict'

export async function checkPortalRefresh(browser, origin) {
  const application = {
    id: 'app-1',
    developer_id: 'dev',
    name: 'Example app',
    description: '',
    enabled: true,
    api_ids: ['api-1'],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  const api = {
    id: 'api-1',
    name: 'Example API',
    method: 'GET',
    path: '/api/example',
    group_id: 'group',
    public_request: { format: 'none' },
    public_response: { mode: 'single', format: 'json', status: 200 },
  }
  for (const pageName of ['applications', 'debug']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let mode = 'ready'
    let release
    let started
    let waiting = new Promise((resolve) => {
      started = resolve
    })
    let writes = 0
    let credentialWrites = 0
    let record = { ...application }
    try {
      await page.route('**/manage/**', async (route) => {
        const request = route.request()
        const path = new URL(request.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { id: 'dev', email: 'dev@example.test', role: 'developer' },
          })
        if (path === '/manage/portal/applications' && request.method() !== 'GET') {
          writes++
          return route.fulfill({ json: record })
        }
        if (path === '/manage/portal/applications/app-1' && request.method() === 'PUT') {
          writes++
          return route.fulfill({ json: record })
        }
        if (path === '/manage/portal/catalog') {
          if (mode === 'hold') {
            await new Promise((resolve) => {
              release = resolve
              started()
            })
            return route.fulfill({ status: 503, json: { message: 'Catalog unavailable' } })
          }
          if (mode === 'unauthenticated')
            return route.fulfill({ status: 401, json: { message: 'Unauthorized' } })
          if (mode === 'forbidden')
            return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
          return route.fulfill({ json: [api] })
        }
        if (path === '/manage/portal/applications') return route.fulfill({ json: [record] })
        return route.fulfill({ json: [] })
      })
      await page.route('**/auth/apps/app-1/credentials', (route) => {
        if (route.request().method() === 'POST') {
          credentialWrites++
          return route.fulfill({
            json: {
              app_key: 'sample-key',
              app_secret: 'sample-secret',
              credential_id: 'credential-1',
            },
          })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + (pageName === 'debug' ? '/#debug?api=api-1' : '/#applications'))
      if (pageName === 'debug') {
        await page.getByText('Authentication', { exact: true }).click()
        await page.getByLabel('Bearer token', { exact: true }).fill('example-token')
        await page.getByText('Parameters', { exact: true }).click()
        await page.getByLabel('Query parameters').fill('keep=this')
      } else await page.getByText('Example app', { exact: true }).waitFor()
      const action =
        pageName === 'debug'
          ? page.getByRole('button', { name: 'Send request', exact: true })
          : page.getByRole('button', { name: 'Edit application Example app (app-1)', exact: true })
      mode = 'hold'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await waiting
      assert.equal(await action.isDisabled(), true)
      if (pageName === 'debug')
        assert.equal(await page.getByLabel('Query parameters').inputValue(), 'keep=this')
      else await page.getByText('Example app', { exact: true }).waitFor()
      release()
      await page.getByText('Catalog unavailable', { exact: false }).waitFor()
      assert.equal(await action.isDisabled(), true)
      if (pageName === 'debug')
        assert.equal(await page.getByLabel('Query parameters').inputValue(), 'keep=this')
      else await page.getByText('Example app', { exact: true }).waitFor()
      mode = 'ready'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByText('Catalog unavailable', { exact: false }).waitFor({ state: 'detached' })
      await page.waitForFunction(
        () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
      )
      assert.equal(await action.isEnabled(), true)
      mode = 'unauthenticated'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
      assert.equal(await action.isVisible(), false)
      mode = 'ready'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await action.waitFor()
      if (pageName === 'debug') {
        assert.equal(await page.getByLabel('Query parameters').inputValue(), 'keep=this')
      } else {
        await page
          .getByRole('button', {
            name: 'Application credentials for Example app (app-1)',
            exact: true,
          })
          .click()
        const credentials = page.getByRole('dialog', {
          name: 'Application credentials',
          exact: true,
        })
        await credentials.getByRole('button', { name: 'Generate credential', exact: true }).click()
        await credentials.getByText('sample-secret', { exact: true }).waitFor()
        mode = 'hold'
        waiting = new Promise((resolve) => {
          started = resolve
        })
        await page.locator('button[aria-label="Refresh"]').evaluate((button) => button.click())
        await waiting
        assert.equal(
          await credentials
            .getByRole('button', { name: 'Generate credential', exact: true })
            .isDisabled(),
          true,
        )
        release()
        await credentials.getByText('sample-secret', { exact: true }).waitFor()
        await credentials
          .getByText(/data.*refresh|refresh.*data/i)
          .first()
          .waitFor()
        assert.equal(credentialWrites, 1)
        mode = 'ready'
        await page.locator('button[aria-label="Refresh"]').evaluate((button) => button.click())
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        await credentials.getByRole('button', { name: 'Close', exact: true }).click()
        await page
          .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
          .getByRole('button', { name: 'Continue', exact: true })
          .click()
        await action.click()
        const dialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
        await dialog.getByLabel('Application name', { exact: true }).fill('Unsaved change')
        record = { ...record, description: 'Changed elsewhere' }
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await dialog.getByText(/changed|no longer exists/i).waitFor()
        assert.equal(
          await dialog.getByLabel('Application name', { exact: true }).inputValue(),
          'Unsaved change',
        )
        assert.equal(
          await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
          true,
        )
        assert.equal(writes, 0)
      }
    } finally {
      release?.()
      await page.context().close()
    }
  }
  console.log('PASS portal refresh preserves drafts and blocks stale writes')
}
