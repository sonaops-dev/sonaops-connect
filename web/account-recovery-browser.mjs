import assert from 'node:assert/strict'

export async function checkAccountRecovery(browser, consoleOrigin, portalOrigin) {
  const settings = {
    title: 'Test',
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
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      return route.fulfill({
        json: path.endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : path.endsWith('/settings')
            ? settings
            : {},
      })
    })
    let release
    let started
    const pending = new Promise((resolve) => {
      release = resolve
    })
    const sent = new Promise((resolve) => {
      started = resolve
    })
    await page.route('**/auth/account', async (route) => {
      started()
      await pending
      await route.fulfill({ status: 503, json: { message: 'Unavailable' } })
    })
    await page.goto(consoleOrigin + '/#settings')
    await page.getByRole('button', { name: 'Change email', exact: true }).click()
    let dialog = page.getByRole('dialog', { name: 'Change sign-in email' })
    await dialog.getByLabel('New sign-in email').fill('new@example.test')
    await dialog.getByLabel('Current password', { exact: true }).fill('sample-password')
    await dialog.getByRole('button', { name: 'Save email' }).click()
    await sent
    assert.equal(await dialog.getByLabel('New sign-in email').isDisabled(), true)
    assert.equal(await dialog.getByLabel('Current password', { exact: true }).isDisabled(), true)
    assert.equal(
      await page.evaluate(() => {
        const e = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(e)
        return e.defaultPrevented
      }),
      true,
    )
    await page.evaluate(() => {
      location.hash = '#overview'
    })
    await page.waitForFunction(() => location.hash === '#settings')
    assert.equal(await dialog.count(), 1)
    release()
    await dialog.getByText(/The email change may have succeeded/).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Save email' }).count(), 0)
    assert.equal(
      await dialog.getByRole('link', { name: 'Go to sign in' }).getAttribute('href'),
      '/auth/login',
    )
    await dialog.getByRole('button', { name: 'Close', exact: true }).click()
    await page.route('**/auth/logout-all', (route) => route.abort())
    await page.getByRole('button', { name: 'Sign out on all devices', exact: true }).click()
    dialog = page.getByRole('dialog', { name: 'Sign out on all devices', exact: true })
    await dialog.getByRole('button', { name: 'Confirm sign-out' }).click()
    await dialog.getByText(/Sign-out may have succeeded/).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Confirm sign-out' }).count(), 0)
  } finally {
    await page.context().close()
  }
  const portal = await browser.newPage({ locale: 'en-US' })
  portal.setDefaultTimeout(10000)
  try {
    await portal.route('**/manage/**', (route) =>
      route.fulfill({
        json: new URL(route.request().url()).pathname.endsWith('/session')
          ? { role: 'developer', email: 'dev@example.test' }
          : [],
      }),
    )
    let attempt = 0
    await portal.route('**/auth/account', (route) => {
      attempt++
      return attempt === 1
        ? route.fulfill({ status: 400, json: { message: 'Invalid password' } })
        : route.abort()
    })
    await portal.goto(portalOrigin + '/#account')
    await portal.getByRole('button', { name: 'Change password', exact: true }).click()
    const dialog = portal.getByRole('dialog', { name: 'Change password', exact: true })
    await dialog.getByLabel('Current password', { exact: true }).fill('old-password')
    await dialog.getByLabel('New password', { exact: true }).fill('new-password')
    await dialog.getByRole('button', { name: 'Save password' }).click()
    await dialog.locator('.error-notice').waitFor()
    assert.equal(await dialog.getByText(/The password change may have succeeded/).count(), 0)
    assert.equal(
      await dialog.getByLabel('New password', { exact: true }).inputValue(),
      'new-password',
    )
    await dialog.getByRole('button', { name: 'Save password' }).click()
    await dialog.getByText(/The password change may have succeeded/).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Save password' }).count(), 0)
    await dialog.getByRole('button', { name: 'Close', exact: true }).click()
    await portal.route('**/auth/logout-all', (route) => route.fulfill({ status: 204 }))
    await portal.route('**/auth/login', (route) =>
      route.fulfill({ contentType: 'text/html', body: '<title>Sign in</title>' }),
    )
    await portal.getByRole('button', { name: 'Sign out on all devices', exact: true }).click()
    await portal
      .getByRole('dialog', { name: 'Sign out on all devices', exact: true })
      .getByRole('button', { name: 'Confirm sign-out', exact: true })
      .click()
    await portal.waitForURL('**/auth/login')
  } finally {
    await portal.context().close()
  }
  console.log('PASS account changes distinguish unknown outcomes and protect in-flight requests')
}
