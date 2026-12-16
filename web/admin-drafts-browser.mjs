import assert from 'node:assert/strict'

export async function checkAdminDrafts(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const developer = {
    id: 'dev1',
    name: 'Example Developer',
    email: 'person@example.test',
    kind: 'individual',
    note: '',
    contact: '',
    phone: '',
    api_ids: ['api1'],
    applications: [],
    application_count: 0,
    enabled: true,
    account_enabled: true,
    must_change_password: false,
    created_at: '2025-01-01T00:00:00Z',
  }
  const api = {
    id: 'api1',
    name: 'Example API',
    method: 'GET',
    path: '/api/example',
    group: 'Example',
    upstream: 'Origin',
  }
  const operator = {
    id: 'op1',
    email: 'operator@example.test',
    enabled: true,
    scopes: ['apis:read'],
    permissions: [],
    must_change_password: false,
  }
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      let data = []
      if (path === '/manage/session')
        data = { id: 'admin', email: 'admin@example.test', role: 'admin' }
      else if (path === '/manage/admin/developers') data = [developer]
      else if (path === '/manage/admin/developers/dev1') data = developer
      else if (path === '/manage/admin/operator-accounts') data = [operator]
      else if (path === '/manage/admin/management-scopes') data = ['apis:read', 'apis:write']
      else if (path === '/manage/admin/apis') data = [api]
      return route.fulfill({ json: data })
    })
    const protectedUnload = async () =>
      assert.equal(
        await page.evaluate(() => {
          const e = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(e)
          return e.defaultPrevented
        }),
        true,
      )
    const rejectClose = async (dialog) => {
      page.once('dialog', (event) => event.dismiss())
      await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
      await dialog.waitFor()
    }
    const acceptClose = async (dialog) => {
      page.once('dialog', (event) => event.accept())
      await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
      await dialog.waitFor({ state: 'detached' })
    }
    await page.goto(origin + '/#operators')
    await page.getByRole('button', { name: 'Edit operation scopes' }).click()
    let dialog = page.getByRole('dialog', { name: 'Edit operation scopes' })
    await dialog.getByRole('checkbox', { name: 'apis:write' }).locator('..').click()
    await protectedUnload()
    await rejectClose(dialog)
    assert.equal(await dialog.getByRole('checkbox', { name: 'apis:write' }).isChecked(), true)
    page.once('dialog', (event) => event.dismiss())
    await page.evaluate(() => {
      location.hash = '#apis'
    })
    await page.waitForFunction(() => location.hash === '#operators')
    await acceptClose(dialog)
    await page.getByRole('button', { name: 'Resource permissions' }).click()
    dialog = page.getByRole('dialog', { name: 'Resource permissions' })
    await dialog.getByRole('button', { name: 'Add resource permission' }).click()
    await protectedUnload()
    await rejectClose(dialog)
    await dialog.getByLabel('Permission operation').waitFor()
    await acceptClose(dialog)
    await page.goto(origin + '/#developers')
    await page.getByRole('button', { name: 'Manage developer' }).click()
    await page.getByRole('button', { name: 'Edit developer' }).click()
    dialog = page.getByRole('dialog', { name: 'Edit developer' })
    await dialog.getByLabel('Name', { exact: true }).fill('Unsaved developer')
    await protectedUnload()
    await rejectClose(dialog)
    assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Unsaved developer')
    await acceptClose(dialog)
    await page.getByRole('button', { name: 'Edit API grants' }).click()
    dialog = page.getByRole('dialog', { name: 'Edit API grants' })
    await dialog
      .getByRole('checkbox', { name: /^Example API / })
      .locator('..')
      .click()
    await protectedUnload()
    await rejectClose(dialog)
    assert.equal(await dialog.getByRole('checkbox', { name: /^Example API / }).isChecked(), false)
    await acceptClose(dialog)
    console.log('PASS operator and developer draft protection')
  } finally {
    await page.context().close()
  }
}
