import assert from 'node:assert/strict'

export async function checkSettingsRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let settings = {
    title: 'Original',
    support_email: '',
    session_minutes: 60,
    token_seconds: 300,
    default_timeout_ms: 1000,
    default_rate_per_minute: 100,
    default_breaker_failures: 5,
    default_breaker_cooldown_ms: 1000,
    max_streams_per_application: 10,
    max_streams_per_api: 10,
    max_streams_per_upstream: 10,
    max_streams_per_instance: 10,
    call_retention_days: 30,
    audit_retention_days: 30,
  }
  let mode = 'ready'
  let release
  let started
  let waiting = new Promise((resolve) => {
    started = resolve
  })
  let writes = 0
  try {
    await page.route('**/manage/**', async (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/settings' && req.method() === 'PATCH') {
        writes++
        settings = req.postDataJSON()
        return route.fulfill({ json: settings })
      }
      if (path === '/manage/admin/settings') {
        if (mode === 'forbidden')
          return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
        if (mode === 'hold') {
          await new Promise((resolve) => {
            release = resolve
            started()
          })
          return route.fulfill({ status: 503, json: { message: 'Settings unavailable' } })
        }
        return route.fulfill({ json: settings })
      }
      if (path === '/manage/admin/gateway-status')
        return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
      return route.fulfill({ json: {} })
    })
    await page.goto(origin + '/#settings')
    const name = page.getByLabel('Platform name', { exact: true })
    const save = page.getByRole('button', { name: 'Save settings', exact: true })
    await name.fill('My draft')
    mode = 'hold'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await waiting
    assert.equal(await name.inputValue(), 'My draft')
    assert.equal(await save.isDisabled(), true)
    release()
    await page.getByText('Settings unavailable', { exact: true }).waitFor()
    assert.equal(await name.inputValue(), 'My draft')
    assert.equal(await save.isDisabled(), true)
    assert.equal(writes, 0)
    mode = 'ready'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(await name.inputValue(), 'My draft')
    assert.equal(await save.isEnabled(), true)
    settings = { ...settings, title: 'Changed elsewhere' }
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText(/Settings changed on the server/).waitFor()
    assert.equal(await name.inputValue(), 'My draft')
    assert.equal(await save.isDisabled(), true)
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.getByRole('button', { name: 'Use latest settings', exact: true }).click()
    assert.equal(await name.inputValue(), 'My draft')
    page.once('dialog', (dialog) => dialog.accept())
    await page.getByRole('button', { name: 'Use latest settings', exact: true }).click()
    assert.equal(await name.inputValue(), 'Changed elsewhere')
    assert.equal(await save.isEnabled(), true)
    assert.equal(writes, 0)
    await page.getByRole('button', { name: 'Change password', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Change password', exact: true })
    await dialog.getByLabel('New password', { exact: true }).fill('draft-password')
    mode = 'forbidden'
    await page.locator('button[aria-label="Refresh"]').evaluate((button) => button.click())
    await page.getByText('You no longer have permission to view this data.').waitFor()
    await dialog.waitFor({ state: 'hidden' })
    mode = 'ready'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await dialog.waitFor({ state: 'visible' })
    assert.equal(
      await dialog.getByLabel('New password', { exact: true }).inputValue(),
      'draft-password',
    )
    console.log('PASS settings refresh preserves edits and prevents stale overwrite')
  } finally {
    release?.()
    await page.context().close()
  }
}
