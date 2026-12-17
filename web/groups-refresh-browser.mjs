import assert from 'node:assert/strict'

export async function checkGroupsRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let mode = 'ok'
  let release
  let started
  let pending = new Promise((resolve) => {
    started = resolve
  })
  let writes = 0
  const group = { id: 'group-1', key: 'orders', name: 'Orders', description: 'Original' }
  try {
    await page.route('**/manage/**', async (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/groups' && req.method() === 'GET') {
        if (mode === 'pending') {
          await new Promise((resolve) => {
            release = resolve
            started()
          })
          return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        }
        if (mode === '401' || mode === '403')
          return route.fulfill({ status: Number(mode), json: { message: 'Denied' } })
        return route.fulfill({ json: [group] })
      }
      if (path === '/manage/admin/groups/group-1' && req.method() === 'PUT') {
        writes++
        mode = 'pending'
        return route.fulfill({ status: 204 })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#groups')
    await page.getByText('Orders', { exact: true }).waitFor()
    await page
      .getByRole('button', { name: `Edit ${group.name} (${group.id})`, exact: true })
      .click()
    const dialog = page.getByRole('dialog', { name: 'Edit API group', exact: true })
    await dialog.getByLabel('Name', { exact: true }).fill('Edited')
    mode = 'pending'
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await pending
    assert.equal(await page.getByText('Orders', { exact: true }).count(), 1)
    assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Edited')
    assert.equal(await dialog.getByRole('button', { name: 'Save', exact: true }).isDisabled(), true)
    release()
    await page.getByText(/displayed data is from the last successful load/).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Save', exact: true }).isDisabled(), true)
    mode = 'ok'
    group.description = 'Changed elsewhere'
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByText(/This record changed or no longer exists/).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Save', exact: true }).isDisabled(), true)
    group.description = 'Original'
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByRole('button', { name: 'Save', exact: true }).waitFor({ state: 'visible' })
    await page.waitForFunction(
      () => !document.querySelector('[role="dialog"] button[type="submit"]')?.disabled,
    )
    pending = new Promise((resolve) => {
      started = resolve
    })
    await dialog.getByRole('button', { name: 'Save', exact: true }).click()
    await pending
    assert.equal(writes, 1)
    release()
    await page.getByText(/displayed data is from the last successful load/).waitFor()
    assert.equal(await page.getByText('Orders', { exact: true }).count(), 1)
    assert.equal(
      await page.getByRole('button', { name: 'New group', exact: true }).isDisabled(),
      true,
    )
    mode = '401'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
    assert.equal(await page.getByText('Orders', { exact: true }).isVisible(), false)
    mode = '403'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('You no longer have permission to view this data.').waitFor()
    assert.equal(await page.getByText('Orders', { exact: true }).isVisible(), false)
    mode = 'ok'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page
      .getByRole('button', { name: `Edit ${group.name} (${group.id})`, exact: true })
      .click()
    await dialog.getByLabel('Name', { exact: true }).fill('Keep this draft')
    mode = '403'
    await page.locator('button[aria-label="Refresh"]').evaluate((button) => button.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(await dialog.isVisible(), false)
    mode = 'ok'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await dialog.waitFor({ state: 'visible' })
    assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Keep this draft')
    console.log('PASS groups preserve stale snapshots and block writes until refreshed')
  } finally {
    release?.()
    await page.context().close()
  }
}
