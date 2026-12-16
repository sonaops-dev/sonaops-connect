import assert from 'node:assert/strict'

export async function checkDeveloperRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let data = {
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
  let status = 200
  let writes = 0
  let apis = [
    {
      id: 'api1',
      name: 'Alpha',
      method: 'GET',
      path: '/alpha',
      group_id: 'g',
      upstream_id: 'u',
      revision: 'r1',
    },
    {
      id: 'api2',
      name: 'Beta',
      method: 'GET',
      path: '/beta',
      group_id: 'g',
      upstream_id: 'u',
      revision: 'r1',
    },
  ]
  try {
    await page.route('**/manage/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/developers') return route.fulfill({ json: [data] })
      if (path === '/manage/admin/apis') return route.fulfill({ json: apis })
      if (path === '/manage/admin/developers/dev1' && req.method() === 'GET')
        return status === 200
          ? route.fulfill({ json: data })
          : route.fulfill({ status, json: { message: 'Unavailable' } })
      if (path === '/manage/admin/developers/dev1/account' && req.method() === 'POST') {
        writes++
        status = 503
        return route.fulfill({
          json: {
            id: 'dev1',
            email: data.email,
            initial_password: 'temporary-example',
            expires_at: '2030-01-01T00:00:00Z',
          },
        })
      }
      if (req.method() !== 'GET') {
        writes++
        return route.fulfill({ json: {} })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#developers')
    await page.getByRole('button', { name: 'Create developer', exact: true }).first().click()
    let creation = page.getByRole('dialog', { name: 'Create developer', exact: true })
    await creation.getByLabel('Name', { exact: true }).fill('Draft')
    await creation.getByLabel('Sign-in email', { exact: true }).fill('draft@example.test')
    await creation.locator('label').filter({ hasText: 'Alpha' }).click()
    apis = [apis[0], { ...apis[1], name: 'Changed unrelated' }]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await creation
        .getByRole('button', { name: 'Create and generate password', exact: true })
        .isDisabled(),
      false,
    )
    apis = [{ ...apis[0], name: 'Changed selected' }, apis[1]]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await creation.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await creation
        .getByRole('button', { name: 'Create and generate password', exact: true })
        .isDisabled(),
      true,
    )
    page.once('dialog', (dialog) => dialog.accept())
    await creation.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByRole('button', { name: /Manage developer Example/ }).click()
    await page.getByRole('button', { name: 'Edit developer', exact: true }).click()
    let modal = page.getByRole('dialog', { name: 'Edit developer', exact: true })
    await modal.getByLabel('Name', { exact: true }).fill('Unsaved name')
    status = 503
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await modal.getByText(/Data is updating or may be out of date/).waitFor()
    assert.equal(await modal.getByLabel('Name', { exact: true }).inputValue(), 'Unsaved name')
    assert.equal(
      await modal.getByRole('button', { name: 'Save developer', exact: true }).isDisabled(),
      true,
    )
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    status = 200
    data = { ...data, name: 'Updated elsewhere' }
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await modal.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await modal.getByRole('button', { name: 'Save developer', exact: true }).isDisabled(),
      true,
    )
    page.once('dialog', (dialog) => dialog.accept())
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByRole('button', { name: 'Edit API grants', exact: true }).click()
    modal = page.getByRole('dialog', { name: 'Edit API grants', exact: true })
    await modal.locator('label').filter({ hasText: 'Changed selected' }).click()
    apis = [apis[0], { ...apis[1], name: 'Changed unrelated again' }]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await modal.getByRole('button', { name: 'Preview changes', exact: true }).isDisabled(),
      false,
    )
    apis = [{ ...apis[0], name: 'Changed selected again' }, apis[1]]
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await modal.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await modal.getByRole('button', { name: 'Preview changes', exact: true }).isDisabled(),
      true,
    )
    page.once('dialog', (dialog) => dialog.accept())
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByRole('button', { name: 'Edit API grants', exact: true }).click()
    modal = page.getByRole('dialog', { name: 'Edit API grants', exact: true })
    status = 503
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await modal.getByText(/Data is updating or may be out of date/).waitFor()
    assert.equal(
      await modal.getByRole('button', { name: 'Preview changes', exact: true }).isDisabled(),
      true,
    )
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    status = 200
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByRole('button', { name: 'Reset password', exact: true }).click()
    modal = page.getByRole('dialog', { name: 'Reset developer password', exact: true })
    data = { ...data, email: 'changed@example.test' }
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await modal.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(
      await modal
        .getByRole('button', { name: 'Generate temporary password', exact: true })
        .isDisabled(),
      true,
    )
    assert.equal(writes, 0)
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByRole('button', { name: 'Reset password', exact: true }).click()
    modal = page.getByRole('dialog', { name: 'Reset developer password', exact: true })
    await modal.getByRole('button', { name: 'Generate temporary password', exact: true }).click()
    const issued = page.getByRole('dialog', {
      name: 'Temporary developer credentials',
      exact: true,
    })
    await issued.getByText('temporary-example', { exact: true }).waitFor()
    assert.equal(writes, 1)
    assert.equal(
      await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
      }),
      true,
    )
    console.log('PASS developer details retain drafts and block stale writes')
  } finally {
    await page.context().close()
  }
}
