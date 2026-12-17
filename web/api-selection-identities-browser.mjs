import assert from 'node:assert/strict'

export async function checkAPISelectionIdentities(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let submitted
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/catalog')
        return route.fulfill({
          json: ['api-1', 'api-2'].map((id) => ({
            id,
            name: 'Orders',
            group_id: 'group',
            method: 'GET',
            path: '/api/orders',
          })),
        })
      if (path === '/manage/portal/applications' && request.method() === 'POST') {
        submitted = request.postDataJSON()
        return route.fulfill({
          status: 201,
          json: {
            ...submitted,
            id: 'app-1',
            developer_id: 'dev',
            enabled: true,
            created_at: '2026-01-01T00:00:00Z',
          },
        })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#applications')
    await page.getByRole('button', { name: 'Create application', exact: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Create application', exact: true })
    await dialog.getByLabel('Application name', { exact: true }).fill('Example')
    await dialog.getByText('API scope', { exact: true }).click()
    const first = dialog.getByRole('checkbox', {
      name: 'Orders GET /api/orders (api-1)',
      exact: true,
    })
    const second = dialog.getByRole('checkbox', {
      name: 'Orders GET /api/orders (api-2)',
      exact: true,
    })
    await first.waitFor({ state: 'attached' })
    await second.focus()
    await page.keyboard.press('Space')
    assert.equal(
      await second.evaluate((input) => getComputedStyle(input.closest('label')).outlineStyle),
      'solid',
    )
    assert.equal(
      await second.evaluate((input) => getComputedStyle(input.closest('label')).outlineColor),
      'rgb(0, 106, 112)',
    )
    await page.evaluate(() => document.body.setAttribute('arco-theme', 'dark'))
    assert.equal(
      await second.evaluate((input) => getComputedStyle(input.closest('label')).outlineColor),
      'rgb(157, 224, 216)',
    )
    assert.equal(await first.isChecked(), false)
    assert.equal(await second.isChecked(), true)
    await dialog.getByRole('button', { name: 'Save application', exact: true }).click()
    await dialog.waitFor({ state: 'detached' })
    assert.deepEqual(submitted.api_ids, ['api-2'])
    console.log('PASS API scope selection distinguishes duplicate names and routes')
  } finally {
    await page.context().close()
  }
}
