import assert from 'node:assert/strict'

export async function checkCredentialChildAccess(browser, consoleOrigin, portalOrigin) {
  for (const kind of ['portal', 'console']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let mode = 200
    let writes = 0
    const app = {
      id: 'app-1',
      developer_id: 'dev',
      name: 'Example app',
      description: '',
      enabled: true,
      api_ids: [],
      ip_allowlist: [],
      created_at: '2025-01-01T00:00:00Z',
    }
    const client = {
      id: 'client-1',
      client_id: 'client-id',
      name: 'Example',
      description: '',
      enabled: true,
      allow_rest: true,
      allow_mcp: false,
      scopes: [],
      allowed_cidrs: [],
      requests_per_minute: 600,
    }
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { role: kind === 'portal' ? 'developer' : 'admin', email: 'user@example.test' },
          })
        if (path === '/manage/portal/applications') return route.fulfill({ json: [app] })
        if (path === '/manage/admin/management-clients') return route.fulfill({ json: [client] })
        if (path === '/manage/admin/management-endpoints')
          return route.fulfill({ json: { origin: 'https://example.test' } })
        if (path === '/manage/admin/management-clients/client-1/credentials') {
          if (req.method() === 'POST') {
            writes++
            mode = 401
            return route.fulfill({
              json: {
                client_id: 'client-id',
                client_secret: 'sample-secret',
                expires_at: '2030-01-01T00:00:00Z',
              },
            })
          }
          return mode === 200
            ? route.fulfill({
                json: [
                  {
                    id: 'private-id',
                    created_at: '2025-01-01T00:00:00Z',
                    expires_at: '2030-01-01T00:00:00Z',
                  },
                ],
              })
            : route.fulfill({ status: mode, json: { message: 'Denied' } })
        }
        return route.fulfill({ json: [] })
      })
      await page.route('**/auth/apps/app-1/credentials', (route) => {
        if (route.request().method() === 'POST') {
          writes++
          mode = 401
          return route.fulfill({
            json: { app_key: 'app-key', app_secret: 'sample-secret', credential_id: 'new-id' },
          })
        }
        return mode === 200
          ? route.fulfill({ json: [{ id: 'private-id', created_at: '2025-01-01T00:00:00Z' }] })
          : route.fulfill({ status: mode, json: { message: 'Denied' } })
      })
      await page.goto(
        kind === 'portal'
          ? portalOrigin + '/#applications'
          : consoleOrigin + '/#management-clients',
      )
      await page
        .getByRole('button', {
          name:
            kind === 'portal'
              ? 'Application credentials for Example app (app-1)'
              : 'Credentials Example (client-id)',
          exact: true,
        })
        .click()
      const dialog = page.getByRole('dialog', {
        name: kind === 'portal' ? 'Application credentials' : 'Credentials for Example',
        exact: true,
      })
      await dialog.getByText('private-id', { exact: true }).waitFor()
      const issue = dialog.getByRole('button', {
        name: kind === 'portal' ? 'Generate credential' : 'Issue credential',
        exact: true,
      })
      await issue.click()
      await dialog.getByText('Sign in', { exact: true }).waitFor()
      assert.equal(await dialog.getByText('private-id', { exact: true }).isVisible(), false)
      assert.equal(await issue.isDisabled(), true)
      if (kind === 'portal') await dialog.getByText('sample-secret', { exact: true }).waitFor()
      else
        assert.equal(
          await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
          'sample-secret',
        )
      mode = 403
      await dialog
        .getByRole('button', { name: kind === 'portal' ? 'Refresh' : 'Retry refresh', exact: true })
        .click()
      await dialog.getByText('Sign in', { exact: true }).waitFor({ state: 'detached' })
      assert.equal(await dialog.getByText('private-id', { exact: true }).isVisible(), false)
      assert.equal(await issue.isDisabled(), true)
      mode = 200
      await dialog
        .getByRole('button', { name: kind === 'portal' ? 'Refresh' : 'Retry refresh', exact: true })
        .click()
      await dialog.getByText('private-id', { exact: true }).waitFor()
      assert.equal(writes, 1)
    } finally {
      await page.context().close()
    }
  }
  console.log(
    'PASS independent credential access loss hides snapshots and preserves issued secrets',
  )
}
