import assert from 'node:assert/strict'

export async function checkConsoleAccessRefresh(browser, origin) {
  for (const kind of ['operator', 'client']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let mode = 'ok'
    let writes = 0
    const operator = {
      id: 'operator-id',
      email: 'operator@example.test',
      enabled: true,
      scopes: [],
      permissions: [],
      must_change_password: false,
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
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (
          path === '/manage/admin/operator-accounts/operator-id/account' &&
          req.method() === 'POST'
        ) {
          writes++
          return route.fulfill({ status: 204 })
        }
        if (path === '/manage/admin/management-clients/client-1/credentials') {
          if (req.method() === 'POST') {
            writes++
            return route.fulfill({
              json: {
                client_id: 'client-id',
                client_secret: 'sample-secret',
                expires_at: '2030-01-01T00:00:00Z',
              },
            })
          }
          return route.fulfill({ json: [] })
        }
        if (
          path === '/manage/admin/operator-accounts' ||
          path === '/manage/admin/management-clients'
        ) {
          if (mode === 'stale')
            return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
          if (mode === '403') return route.fulfill({ status: 403, json: { message: 'Denied' } })
          return route.fulfill({ json: kind === 'operator' ? [operator] : [client] })
        }
        if (path === '/manage/admin/management-endpoints')
          return route.fulfill({ json: { origin: 'https://example.test' } })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + (kind === 'operator' ? '/#operators' : '/#management-clients'))
      if (kind === 'operator') {
        await page
          .getByRole('button', { name: `Disable for ${operator.email}`, exact: true })
          .click()
        const dialog = page.getByRole('dialog', { name: 'Disable', exact: true })
        mode = 'stale'
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await dialog.getByText(/Data is updating or may be out of date/).waitFor()
        assert.equal(
          await dialog.getByRole('button', { name: 'Disable', exact: true }).isDisabled(),
          true,
        )
        assert.equal(writes, 0)
        mode = 'ok'
        operator.enabled = false
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await dialog.getByText(/This record changed or no longer exists/).waitFor()
        assert.equal(
          await dialog.getByRole('button', { name: 'Disable', exact: true }).isDisabled(),
          true,
        )
      } else {
        await page.getByRole('button', { name: 'Credentials', exact: true }).click()
        const dialog = page.getByRole('dialog', { name: 'Credentials for Example', exact: true })
        await dialog.getByRole('button', { name: 'Issue credential', exact: true }).click()
        await dialog.getByLabel('Client secret', { exact: true }).waitFor()
        mode = 'stale'
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await dialog.getByText(/Data is updating or may be out of date/).waitFor()
        assert.equal(
          await dialog.getByRole('button', { name: 'Issue credential', exact: true }).isDisabled(),
          true,
        )
        assert.equal(
          await dialog.getByLabel('Client secret', { exact: true }).inputValue(),
          'sample-secret',
        )
        mode = '403'
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await page.getByText('You no longer have permission to view this data.').waitFor()
        const recovery = page.getByRole('dialog', { name: 'Credentials', exact: true })
        assert.equal(
          await recovery.getByRole('button', { name: 'Issue credential', exact: true }).count(),
          0,
        )
        assert.equal(
          await recovery.getByLabel('Client secret', { exact: true }).inputValue(),
          'sample-secret',
        )
        assert.equal(writes, 1)
      }
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS operator and management credentials block writes on stale snapshots')
}
