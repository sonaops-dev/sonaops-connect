import assert from 'node:assert/strict'

export async function checkPortalScopeRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const app = {
    id: 'app-1',
    developer_id: 'dev',
    name: 'Example app',
    description: '',
    enabled: true,
    api_ids: ['api-1'],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  let apis = [
    { id: 'api-1', name: 'Selected API', method: 'GET', path: '/selected', group_id: 'group' },
  ]
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/applications') return route.fulfill({ json: [app] })
      if (path === '/manage/portal/catalog') return route.fulfill({ json: apis })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#applications')
    await page
      .getByRole('button', { name: 'Edit application Example app (app-1)', exact: true })
      .click()
    const dialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
    await dialog.getByLabel('Application name').fill('Unsaved')
    apis = [
      ...apis,
      { id: 'api-2', name: 'New API', method: 'POST', path: '/new', group_id: 'group' },
    ]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
      false,
    )
    await dialog.getByText('API scope', { exact: true }).click()
    await dialog
      .getByRole('checkbox', { name: /New API/ })
      .locator('..')
      .click()
    assert.equal(
      await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
      false,
    )
    apis = apis.map((api) => (api.id === 'api-2' ? { ...api, path: '/changed-new' } : api))
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
      true,
    )
    apis = apis.map((api) => (api.id === 'api-2' ? { ...api, path: '/new' } : api))
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
      false,
    )
    apis = apis.map((api) => (api.id === 'api-1' ? { ...api, path: '/changed' } : api))
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await dialog.getByRole('button', { name: 'Save application', exact: true }).isDisabled(),
      true,
    )
    assert.equal(await dialog.getByLabel('Application name').inputValue(), 'Unsaved')
    console.log(
      'PASS application scope tolerates unrelated catalog changes and guards selected APIs',
    )
  } finally {
    await page.context().close()
  }
}
