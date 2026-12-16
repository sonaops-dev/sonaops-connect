import assert from 'node:assert/strict'

export async function checkSettingsDraft(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1280, height: 800 } })
  let releaseSave
  let markSaveStarted
  const saveStarted = new Promise((resolve) => {
    markSaveStarted = resolve
  })
  let server = {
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
  let saves = 0
  let logouts = 0
  await page.route('**/auth/logout', (route) => {
    logouts++
    return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
  })
  await page.route('**/manage/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/manage/session')
      return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
    if (path === '/manage/admin/settings' && request.method() === 'PATCH') {
      saves++
      const payload = request.postDataJSON()
      await new Promise((resolve) => {
        releaseSave = resolve
        markSaveStarted()
      })
      server = payload
      return route.fulfill({ json: server })
    }
    if (path === '/manage/admin/settings') return route.fulfill({ json: server })
    if (path === '/manage/admin/gateway-status')
      return route.fulfill({
        json: {
          instance_id: 'gateway',
          release_id: 0,
          generation: 0,
          schema_version: 1,
          attempted_generation: 0,
        },
      })
    return route.fulfill({ json: {} })
  })
  try {
    await page.goto(origin + '/#settings')
    const name = page.getByLabel('Platform name', { exact: true })
    await name.fill('Unsaved')
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.getByRole('button', { name: 'Account menu for admin@example.test' }).click()
    await page.getByRole('button', { name: 'Sign out', exact: true }).click()
    assert.equal(await name.inputValue(), 'Unsaved')
    assert.equal(logouts, 0)
    assert.equal(
      await page.evaluate(() =>
        window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
      ),
      false,
    )
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(await name.inputValue(), 'Unsaved')
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    assert.equal(new URL(page.url()).hash, '#settings')
    assert.equal(await name.inputValue(), 'Unsaved')
    await page.getByRole('button', { name: 'Save settings', exact: true }).click()
    await saveStarted
    assert.equal(
      await page.getByRole('button', { name: 'Change password', exact: true }).isDisabled(),
      true,
    )
    await page.waitForFunction(
      () => document.querySelector('input[aria-label="Platform name"]')?.disabled,
    )
    assert.equal(
      await page.getByRole('button', { name: 'Refresh', exact: true }).isDisabled(),
      true,
    )
    assert.equal(await name.inputValue(), 'Unsaved')
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    assert.equal(new URL(page.url()).hash, '#settings')
    assert.equal(saves, 1)
    releaseSave()
    await page.getByText('Settings saved', { exact: true }).waitFor()
    assert.equal(await name.inputValue(), 'Unsaved')
    assert.equal(
      await page.evaluate(() =>
        window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
      ),
      true,
    )
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    await page.getByRole('heading', { name: 'Overview', exact: true }).waitFor()
    console.log('PASS settings draft protection, saving lock and clean navigation')
  } finally {
    releaseSave?.()
    await page.context().close()
  }
}
