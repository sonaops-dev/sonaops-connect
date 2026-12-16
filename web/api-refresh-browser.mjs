import assert from 'node:assert/strict'

export async function checkAPIRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let stale = 0
  let tests = 0
  const api = {
    id: 'api-1',
    name: 'Orders',
    method: 'GET',
    path: '/api/orders',
    group_id: 'group',
    upstream_id: 'upstream',
    public_request: { format: 'none' },
    public_response: { format: 'json' },
  }
  let apis = [api]
  let groups = [{ id: 'group', name: 'Selected group', key: 'selected', description: '' }]
  const plan = {
    id: 'plan-1',
    revision: 'revision',
    active_version: 0,
    added: [],
    changed: [],
    removed: [],
    effective_governance: {},
    candidates: [{ api_id: api.id, name: api.name, definition: api }],
  }
  try {
    await page.route('**/manage/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/apis' && req.method() === 'GET')
        return stale
          ? route.fulfill({ status: stale, json: { message: 'Unavailable' } })
          : route.fulfill({ json: apis })
      if (path === '/manage/admin/publish/plan') return route.fulfill({ json: plan })
      if (path === '/manage/admin/groups') return route.fulfill({ json: groups })
      if (path === '/manage/admin/change-sets/plan-1/test') {
        tests++
        return route.fulfill({ json: { passed: true } })
      }
      if (path === '/manage/admin/change-sets/plan-1/review')
        return route.fulfill({ json: { revision: 'reviewed' } })
      if (path === '/manage/admin/change-sets/plan-1/mock')
        return route.fulfill({
          json: {
            url: 'https://example.test/mock',
            token: 'mock-test-secret',
            method: 'GET',
            expires_at: '2030-01-01T00:00:00Z',
          },
        })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#apis')
    const row = page.getByRole('row').filter({ hasText: 'Orders' })
    await row.getByRole('checkbox').locator('..').click()
    await page.getByRole('button', { name: /Publish selected APIs/ }).click()
    const dialog = page.getByRole('dialog', { name: 'Preview and publish', exact: true })
    const sample = dialog.getByLabel('Asserted test case for Orders')
    await sample.fill('{"input":{},"expected_upstream":{}}')
    await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).click()
    await dialog.getByRole('button', { name: 'Review tested changes', exact: true }).click()
    await dialog.getByRole('button', { name: 'Issue mock credential', exact: true }).click()
    await dialog.getByLabel('Mock credential', { exact: true }).waitFor()
    apis = [api, { ...api, id: 'api-2', name: 'Unrelated', path: '/api/unrelated' }]
    groups = [...groups, { id: 'group-2', name: 'Unrelated group', key: 'other', description: '' }]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      false,
    )
    groups = groups.map((group) =>
      group.id === 'group' ? { ...group, name: 'Updated selected group' } : group,
    )
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    groups = groups.map((group) =>
      group.id === 'group' ? { ...group, name: 'Selected group' } : group,
    )
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    apis = [{ ...api, path: '/api/changed' }, apis[1]]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    apis = [api, apis[1]]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    stale = 503
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/Data is updating or may be out of date/).waitFor()
    assert.equal(await sample.inputValue(), '{"input":{},"expected_upstream":{}}')
    assert.equal(
      await dialog.getByLabel('Mock credential', { exact: true }).inputValue(),
      'mock-test-secret',
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    assert.equal(tests, 1)
    page.once('dialog', (prompt) => prompt.dismiss())
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await sample.inputValue(), '{"input":{},"expected_upstream":{}}')
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    stale = 0
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      false,
    )
    assert.equal(
      await dialog.getByLabel('Mock credential', { exact: true }).inputValue(),
      'mock-test-secret',
    )
    stale = 403
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await dialog.waitFor({ state: 'hidden' })
    const recovery = page.getByRole('dialog', { name: 'Mock credential', exact: true })
    assert.equal(
      await recovery.getByLabel('Mock credential', { exact: true }).inputValue(),
      'mock-test-secret',
    )
    stale = 0
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await sample.waitFor()
    assert.equal(await sample.inputValue(), '{"input":{},"expected_upstream":{}}')
    console.log('PASS API release review retains work and blocks stale actions')
  } finally {
    await page.context().close()
  }
}
