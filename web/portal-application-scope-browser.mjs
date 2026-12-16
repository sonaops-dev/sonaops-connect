import assert from 'node:assert/strict'

export async function checkPortalApplicationScope(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const available = '00000000-0000-4000-8000-000000000001'
  const unavailable = '00000000-0000-4000-8000-000000000002'
  const application = {
    id: '00000000-0000-4000-8000-000000000003',
    developer_id: 'dev',
    name: 'Example app',
    description: '',
    enabled: true,
    api_ids: [available, unavailable],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  const unavailableOnly = {
    ...application,
    id: '00000000-0000-4000-8000-000000000004',
    name: 'Unavailable only',
    api_ids: [unavailable],
  }
  let saved
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/applications/' + application.id && request.method() === 'PUT') {
        saved = request.postDataJSON()
        return route.fulfill({ json: application })
      }
      if (path === '/manage/portal/applications')
        return route.fulfill({ json: [application, unavailableOnly] })
      if (path === '/manage/portal/catalog')
        return route.fulfill({
          json: [
            {
              id: available,
              name: 'Available API',
              group_id: 'group',
              method: 'GET',
              path: '/api/available',
            },
          ],
        })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#applications')
    const row = page.getByRole('row').filter({ hasText: 'Example app' })
    await row.getByText('Available API', { exact: true }).waitFor()
    await row.getByText('Unavailable API', { exact: false }).waitFor()
    await row.getByText(unavailable, { exact: true }).waitFor()
    const unavailableRow = page.getByRole('row').filter({ hasText: 'Unavailable only' })
    await unavailableRow.getByText('Unavailable API', { exact: false }).waitFor()
    await unavailableRow.getByText(unavailable, { exact: true }).waitFor()
    await row
      .getByRole('button', {
        name: `Edit application Example app (${application.id})`,
        exact: true,
      })
      .click()
    const dialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
    await dialog.getByText('API scope', { exact: true }).click()
    assert.equal(await dialog.getByRole('checkbox', { name: /^Available API / }).isChecked(), true)
    assert.equal(
      await dialog
        .getByRole('checkbox', { name: new RegExp('Unavailable API.*' + unavailable) })
        .isChecked(),
      true,
    )
    await dialog.getByRole('button', { name: 'Save application', exact: true }).click()
    await dialog.waitFor({ state: 'detached' })
    assert.deepEqual(saved.api_ids, [available, unavailable])
    console.log('PASS portal application scope shows and retains unavailable APIs')
  } finally {
    await page.context().close()
  }
}
