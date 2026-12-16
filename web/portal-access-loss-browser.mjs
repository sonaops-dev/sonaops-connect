import assert from 'node:assert/strict'

export async function checkPortalAccessLoss(browser, origin) {
  for (const kind of ['editor', 'credentials', 'issued']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    const app = {
      id: 'app-1',
      developer_id: 'dev',
      name: 'Protected app',
      description: 'private description',
      enabled: true,
      api_ids: [],
      ip_allowlist: [],
      created_at: '2025-01-01T00:00:00Z',
    }
    let mode = 'ready'
    let writes = 0
    try {
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { id: 'dev', email: 'dev@example.test', role: 'developer' },
          })
        if (path === '/manage/portal/applications')
          return mode === 'ready'
            ? route.fulfill({ json: [app] })
            : route.fulfill({ status: Number(mode), json: { message: 'Denied' } })
        return route.fulfill({ json: [] })
      })
      await page.route('**/auth/apps/app-1/credentials', (route) => {
        if (route.request().method() === 'POST') {
          writes++
          return route.fulfill({
            json: { app_key: 'sample-key', app_secret: 'sample-secret', credential_id: 'new-id' },
          })
        }
        return route.fulfill({
          json: [{ id: 'private-credential-id', created_at: '2025-01-01T00:00:00Z' }],
        })
      })
      await page.goto(origin + '/#applications')
      if (kind === 'editor') {
        await page
          .getByRole('button', { name: 'Edit application Protected app (app-1)', exact: true })
          .click()
        await page
          .getByRole('dialog', { name: 'Edit application' })
          .getByLabel('Application name')
          .fill('My preserved draft')
      } else {
        await page
          .getByRole('button', {
            name: 'Application credentials for Protected app (app-1)',
            exact: true,
          })
          .click()
        const dialog = page.getByRole('dialog', { name: 'Application credentials', exact: true })
        await dialog.getByText('private-credential-id', { exact: true }).waitFor()
        if (kind === 'issued') {
          await dialog.getByRole('button', { name: 'Generate credential', exact: true }).click()
          await dialog.getByText('sample-secret', { exact: true }).waitFor()
        }
      }
      for (const failure of ['401', '403']) {
        mode = failure
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        if (failure === '401')
          await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
        else await page.getByText('You no longer have permission to view this data.').waitFor()
        assert.equal(await page.getByText('Protected app', { exact: true }).isVisible(), false)
        if (kind === 'editor')
          await page.getByLabel('Application name').waitFor({ state: 'hidden' })
        if (kind !== 'editor')
          assert.equal(
            await page.getByText('private-credential-id', { exact: true }).isVisible(),
            false,
          )
        if (kind === 'issued') {
          const dialog = page.getByRole('dialog', { name: 'Application credentials', exact: true })
          await dialog.getByText('sample-secret', { exact: true }).waitFor()
          assert.equal(
            await dialog.getByRole('button', { name: 'Copy AppSecret', exact: true }).isEnabled(),
            true,
          )
          assert.equal(
            await dialog.getByRole('button', { name: 'Generate credential', exact: true }).count(),
            0,
          )
        }
        mode = 'ready'
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        if (kind === 'editor')
          assert.equal(await page.getByLabel('Application name').inputValue(), 'My preserved draft')
        else await page.getByText('private-credential-id', { exact: true }).waitFor()
      }
      assert.equal(writes, kind === 'issued' ? 1 : 0)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS portal hides protected dialogs after access loss and retains issued secrets')
}
