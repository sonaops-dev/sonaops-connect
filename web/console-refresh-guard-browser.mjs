import assert from 'node:assert/strict'

export async function checkConsoleRefreshGuards(browser, origin) {
  for (const kind of ['applications', 'schemas']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    const path = '/manage/admin/' + kind
    let row =
      kind === 'applications'
        ? {
            id: 'record-1',
            name: 'Example app',
            developer_id: 'developer',
            description: '',
            enabled: true,
            ip_allowlist: [],
          }
        : {
            id: 'record-1',
            name: 'Example schema',
            key: 'example',
            description: '',
            generation: 1,
            definition: { type: 'string' },
          }
    let response = 'ok'
    let writes = 0
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const pathname = new URL(req.url()).pathname
        if (pathname === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (pathname === path && req.method() === 'GET') {
          if (response === 'error')
            return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
          if (response === 'forbidden')
            return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
          return route.fulfill({ json: [row] })
        }
        if (pathname.endsWith('/versions')) return route.fulfill({ json: [] })
        if (pathname.endsWith('/impact'))
          return route.fulfill({ json: { api_ids: [], schema_keys: [] } })
        if (req.method() !== 'GET') {
          writes++
          return route.fulfill({ json: {} })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#' + kind)
      await page.getByText(row.name, { exact: true }).waitFor()
      response = 'error'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page
        .getByRole('alert')
        .filter({ hasText: /out of date|stale|refresh/i })
        .first()
        .waitFor()
      await page.getByText(row.name, { exact: true }).waitFor()
      const edit = page
        .getByRole('button', {
          name: kind === 'applications' ? 'Edit' : 'Inspect / edit',
          exact: true,
        })
        .first()
      assert.equal(await edit.isDisabled(), true)
      response = 'ok'
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await edit.waitFor({ state: 'visible' })
      await page.waitForFunction(
        () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
      )
      assert.equal(await edit.isDisabled(), false)
      if (kind === 'applications') {
        await page.getByRole('button', { name: 'Disable', exact: true }).click()
        const confirmation = page.getByRole('dialog', { name: 'Disable Example app', exact: true })
        row = { ...row, enabled: false }
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await confirmation.getByText(/This record changed or no longer exists/).waitFor()
        const submit = confirmation.getByRole('button', { name: 'Disable', exact: true })
        assert.equal(await submit.isDisabled(), true)
        await submit.evaluate((button) => button.click())
        assert.equal(writes, 0)
        await confirmation.getByRole('button', { name: 'Cancel', exact: true }).click()
      }
      await edit.click()
      const dialog = page.getByRole('dialog', {
        name: kind === 'applications' ? 'Edit application' : 'Shared schema',
        exact: true,
      })
      const name = dialog.getByLabel('Name', { exact: true })
      await name.fill('Unsaved name')
      row = { ...row, name: 'Changed by another operator' }
      await page
        .getByRole('button', { name: 'Refresh', exact: true })
        .evaluate((button) => button.click())
      await dialog.getByText(/This record changed or no longer exists/).waitFor()
      assert.equal(await name.inputValue(), 'Unsaved name')
      const save = dialog.getByRole('button', {
        name: kind === 'applications' ? 'Save' : 'Save draft',
        exact: true,
      })
      assert.equal(await save.isDisabled(), true)
      await save.evaluate((button) => button.click())
      assert.equal(writes, 0)
      response = 'forbidden'
      await page
        .getByRole('button', { name: 'Refresh', exact: true })
        .evaluate((button) => button.click())
      await page
        .getByRole('alert')
        .filter({ hasText: /Forbidden|permission/i })
        .first()
        .waitFor()
      assert.equal(await name.inputValue(), 'Unsaved name')
      assert.equal(await save.isDisabled(), true)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS console application and schema stale write guards')
}
