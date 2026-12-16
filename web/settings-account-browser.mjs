import assert from 'node:assert/strict'

export async function checkSettingsAccountDraft(browser, origin) {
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
  for (const kind of ['password', 'email', 'sessions']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let requests = 0
    let confirmations = 0
    let beforeUnload = 0
    let accept = false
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
      await page.route('**/auth/account', (route) => {
        requests++
        return route.fulfill({ status: 204, body: '' })
      })
      await page.route('**/auth/logout-all', (route) => {
        requests++
        return route.fulfill({ status: 204, body: '' })
      })
      await page.route('**/auth/login**', (route) =>
        route.fulfill({ status: 200, contentType: 'text/html', body: '<title>Sign in</title>' }),
      )
      page.on('dialog', async (dialog) => {
        if (dialog.type() === 'beforeunload') {
          beforeUnload++
          await dialog.dismiss()
          return
        }
        assert.match(dialog.message(), /unsaved platform settings/i)
        confirmations++
        if (accept) await dialog.accept()
        else await dialog.dismiss()
      })
      await page.goto(origin + '/#settings')
      const title = page.getByLabel('Platform name', { exact: true })
      await title.fill('Unsaved title')
      const openName =
        kind === 'password'
          ? 'Change password'
          : kind === 'email'
            ? 'Change email'
            : 'Sign out on all devices'
      const dialogName =
        kind === 'password'
          ? 'Change password'
          : kind === 'email'
            ? 'Change sign-in email'
            : 'Sign out on all devices'
      const submitName =
        kind === 'password' ? 'Save password' : kind === 'email' ? 'Save email' : 'Confirm sign-out'
      await page.getByRole('button', { name: openName, exact: true }).click()
      const dialog = page.getByRole('dialog', { name: dialogName, exact: true })
      if (kind !== 'sessions')
        await dialog.getByLabel('Current password', { exact: true }).fill('old-password')
      if (kind === 'password')
        await dialog.getByLabel('New password', { exact: true }).fill('new-password')
      if (kind === 'email')
        await dialog.getByLabel('New sign-in email', { exact: true }).fill('new@example.test')
      await dialog.getByRole('button', { name: submitName, exact: true }).click()
      assert.equal(confirmations, 1)
      assert.equal(requests, 0)
      assert.equal(await title.inputValue(), 'Unsaved title')
      if (kind === 'password')
        assert.equal(
          await dialog.getByLabel('New password', { exact: true }).inputValue(),
          'new-password',
        )
      accept = true
      await dialog.getByRole('button', { name: submitName, exact: true }).click()
      await page.waitForURL('**/auth/login**')
      assert.equal(confirmations, 2)
      assert.equal(requests, 1)
      assert.equal(beforeUnload, 0)
    } finally {
      await page.context().close()
    }
  }
  const page = await browser.newPage({ locale: 'en-US' })
  let stored = { ...settings }
  let attempts = 0
  let confirmations = 0
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path.endsWith('/settings') && request.method() === 'PATCH') {
        attempts++
        if (attempts === 1) return route.fulfill({ status: 500, json: { message: 'Unavailable' } })
        stored = request.postDataJSON()
        return route.fulfill({ json: stored })
      }
      return route.fulfill({
        json: path.endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : path.endsWith('/settings')
            ? stored
            : {},
      })
    })
    await page.route('**/auth/logout-all', (route) => route.fulfill({ status: 204, body: '' }))
    await page.route('**/auth/login**', (route) => route.fulfill({ status: 200, body: 'Sign in' }))
    page.on('dialog', async (dialog) => {
      confirmations++
      await dialog.dismiss()
    })
    await page.goto(origin + '/#settings')
    const title = page.getByLabel('Platform name', { exact: true })
    await title.fill('Saved title')
    const save = page.getByRole('button', { name: 'Save settings', exact: true })
    await save.click()
    await page.locator('.page-alert').waitFor()
    assert.equal(await title.inputValue(), 'Saved title')
    await page.getByRole('button', { name: 'Sign out on all devices', exact: true }).click()
    let dialog = page.getByRole('dialog', { name: 'Sign out on all devices', exact: true })
    await dialog.getByRole('button', { name: 'Confirm sign-out' }).click()
    assert.equal(confirmations, 1)
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await save.click()
    await page.waitForFunction(() => !document.querySelector('.page-alert'))
    await page.getByRole('button', { name: 'Sign out on all devices', exact: true }).click()
    dialog = page.getByRole('dialog', { name: 'Sign out on all devices', exact: true })
    await dialog.getByRole('button', { name: 'Confirm sign-out' }).click()
    await page.waitForURL('**/auth/login**')
    assert.equal(attempts, 2)
    assert.equal(confirmations, 1)
  } finally {
    await page.context().close()
  }
  console.log('PASS account actions require explicit handling of unsaved platform settings')
}
