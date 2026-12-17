import assert from 'node:assert/strict'

export async function checkHiddenDrawerFocus(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let denied = false
  const app = {
    id: 'app-1',
    developer_id: 'dev-1',
    developer_name: 'Developer',
    name: 'Application',
    enabled: true,
    ip_allowlist: [],
    api_ids: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/applications')
        return denied
          ? route.fulfill({ status: 403, json: { message: 'Denied' } })
          : route.fulfill({ json: [app] })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#applications')
    await page
      .getByRole('button', { name: 'Edit application Application (app-1)', exact: true })
      .click()
    const dialog = page.getByRole('dialog', { name: 'Edit application', exact: true })
    await dialog.getByLabel('Name', { exact: true }).fill('Preserved draft')
    denied = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).evaluate((b) => b.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await dialog.waitFor({ state: 'hidden' })
    const refresh = page.getByRole('button', { name: 'Refresh', exact: true })
    await refresh.focus()
    await page.keyboard.press('Tab')
    assert.equal(
      await refresh.evaluate((el) => document.activeElement === el),
      false,
      'Hidden drawer must not trap keyboard focus',
    )
    denied = false
    await refresh.click()
    await dialog.waitFor({ state: 'visible' })
    assert.equal(await dialog.getByLabel('Name', { exact: true }).inputValue(), 'Preserved draft')
    await dialog.focus()
    await page.keyboard.press('Shift+Tab')
    assert.equal(
      await dialog.evaluate((el) => el.contains(document.activeElement)),
      true,
      'Restored drawer must trap keyboard focus',
    )
    console.log('PASS hidden drawer releases keyboard focus and restores its draft')
  } finally {
    await page.context().close()
  }
}

export async function checkNestedSecretFocus(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let denied = false
  const app = {
    id: 'app-1',
    developer_id: 'dev',
    name: 'Protected app',
    description: '',
    enabled: true,
    api_ids: [],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/applications')
        return denied
          ? route.fulfill({ status: 403, json: { message: 'Denied' } })
          : route.fulfill({ json: [app] })
      return route.fulfill({ json: [] })
    })
    await page.route('**/auth/apps/app-1/credentials', (route) =>
      route.fulfill({
        json:
          route.request().method() === 'POST'
            ? { app_key: 'sample-key', app_secret: 'sample-secret', credential_id: 'new-id' }
            : [],
      }),
    )
    await page.goto(origin + '/#applications')
    await page
      .getByRole('button', { name: 'Edit application Protected app (app-1)', exact: true })
      .click()
    const editor = page.getByRole('dialog', { name: 'Edit application', exact: true })
    await editor.getByLabel('Application name').fill('Preserved draft')
    await editor.getByText('Credentials', { exact: true }).click()
    await editor.getByRole('button', { name: 'Application credentials', exact: true }).click()
    const secret = page.getByRole('dialog', { name: 'Application credentials', exact: true })
    await secret.waitFor()
    await editor.waitFor({ state: 'hidden' })
    assert.equal(await page.getByRole('dialog').count(), 1)
    await secret.getByRole('button', { name: 'Close', exact: true }).click()
    await editor.waitFor({ state: 'visible' })
    const credentialButton = editor.getByRole('button', {
      name: 'Application credentials',
      exact: true,
    })
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Application credentials',
    )
    assert.equal(await credentialButton.evaluate((el) => el === document.activeElement), true)
    await credentialButton.click()
    await secret.getByRole('button', { name: 'Generate credential', exact: true }).click()
    await secret.getByText('sample-secret', { exact: true }).waitFor()
    denied = true
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await editor.waitFor({ state: 'hidden' })
    await secret.focus()
    await page.keyboard.press('Shift+Tab')
    assert.equal(await secret.evaluate((el) => el.contains(document.activeElement)), true)
    denied = false
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page
      .getByText('You no longer have permission to view this data.')
      .waitFor({ state: 'hidden' })
    await secret.focus()
    await page.keyboard.press('Shift+Tab')
    assert.equal(
      await secret.evaluate((el) => el.contains(document.activeElement)),
      true,
      'Recovery must retain focus in the top secret dialog',
    )
    await secret.getByRole('button', { name: 'Hide saved secret', exact: true }).click()
    await secret.getByRole('button', { name: 'Close', exact: true }).click()
    await editor.waitFor({ state: 'visible' })
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Application credentials',
    )
    assert.equal(await credentialButton.evaluate((el) => el === document.activeElement), true)
    assert.equal(await editor.getByLabel('Application name').inputValue(), 'Preserved draft')
    assert.equal(
      await editor.evaluate((el) => !!el.closest('[inert], [aria-hidden="true"]')),
      false,
    )
    await editor.focus()
    await page.keyboard.press('Shift+Tab')
    assert.equal(await editor.evaluate((el) => el.contains(document.activeElement)), true)
    await credentialButton.click()
    await secret.getByRole('button', { name: 'Generate credential', exact: true }).click()
    await secret.getByText('sample-secret', { exact: true }).waitFor()
    denied = true
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .evaluate((button) => button.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await secret.getByRole('button', { name: 'Close', exact: true }).click()
    await page
      .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
      .getByRole('button', { name: 'Continue', exact: true })
      .click()
    await secret.waitFor({ state: 'hidden' })
    denied = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await editor.waitFor({ state: 'visible' })
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Application credentials',
    )
    // The nested confirmation can finish its enter transition after it closes.
    await page.waitForTimeout(500)
    assert.equal(await credentialButton.evaluate((el) => el === document.activeElement), true)
    const saveButton = editor.getByRole('button', { name: 'Save application', exact: true })
    await saveButton.focus()
    await page.waitForTimeout(100)
    assert.equal(await saveButton.evaluate((el) => el === document.activeElement), true)
    // Headless Chromium keeps the page focused across tabs; simulate window focus loss.
    await page.evaluate(() => {
      Object.defineProperty(document, 'hasFocus', { configurable: true, value: () => false })
    })
    await saveButton.evaluate((button) => button.blur())
    await page.waitForTimeout(100)
    assert.equal(await page.evaluate(() => document.activeElement === document.body), true)
    await page.evaluate(() => delete document.hasFocus)
    await saveButton.focus()
    page.once('dialog', (dialog) => dialog.accept())
    await editor.getByRole('button', { name: 'Cancel', exact: true }).click()
    await editor.waitFor({ state: 'hidden' })
    await page
      .getByRole('button', { name: 'Edit application Protected app (app-1)', exact: true })
      .click()
    await editor.waitFor({ state: 'visible' })
    await page.waitForFunction(() => document.activeElement?.getAttribute('role') === 'dialog')
    assert.equal(await editor.evaluate((el) => el === document.activeElement), true)
    console.log('PASS nested secret keeps focus through access loss and editor recovery')
  } finally {
    await page.context().close()
  }
}
