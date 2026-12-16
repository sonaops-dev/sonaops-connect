import assert from 'node:assert/strict'

export async function checkSecretInputs(browser, consoleOrigin, portalOrigin) {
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
  const consolePage = await browser.newPage({
    locale: 'en-US',
    viewport: { width: 320, height: 700 },
  })
  try {
    await consolePage.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      return route.fulfill({
        json: path.endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : path.endsWith('/settings')
            ? settings
            : {},
      })
    })
    await consolePage.goto(consoleOrigin + '/#settings')
    await consolePage.getByRole('button', { name: 'Change password', exact: true }).click()
    const dialog = consolePage.getByRole('dialog', { name: 'Change password', exact: true })
    const input = dialog.getByLabel('Current password', { exact: true })
    await input.fill('sample-password')
    assert.equal(await input.getAttribute('type'), 'password')
    assert.equal(await input.getAttribute('autocomplete'), 'current-password')
    await input.focus()
    await consolePage.keyboard.press('Tab')
    const show = dialog.getByRole('button', { name: 'Show Current password', exact: true })
    assert.equal(await show.evaluate((element) => element === document.activeElement), true)
    assert.equal(await show.evaluate((element) => !!element.closest('label')), false)
    assert.equal(await show.getAttribute('aria-controls'), await input.getAttribute('id'))
    await consolePage.keyboard.press('Space')
    assert.equal(await input.getAttribute('type'), 'text')
    assert.equal(await input.inputValue(), 'sample-password')
    await consolePage.keyboard.press('Space')
    assert.equal(await input.getAttribute('type'), 'password')
  } finally {
    await consolePage.context().close()
  }
  const portal = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 700 } })
  try {
    await portal.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const json = path.endsWith('/session')
        ? { role: 'developer', email: 'dev@example.test' }
        : path.endsWith('/catalog')
          ? [
              {
                id: 'one',
                name: 'Example',
                method: 'GET',
                path: '/api/one',
                public_request: { format: 'none' },
                public_response: { mode: 'single', format: 'json', status: 200 },
              },
            ]
          : []
      return route.fulfill({ json })
    })
    await portal.goto(portalOrigin + '/#debug?api=one')
    await portal.getByText('Authentication', { exact: true }).click()
    const token = portal.getByLabel('Bearer token', { exact: true })
    await token.fill('example-token')
    assert.equal(await token.getAttribute('type'), 'password')
    await token.focus()
    await portal.keyboard.press('Tab')
    const show = portal.getByRole('button', { name: 'Show Bearer token', exact: true })
    assert.equal(await show.evaluate((element) => element === document.activeElement), true)
    await portal.keyboard.press('Enter')
    assert.equal(await token.getAttribute('type'), 'text')
    assert.equal(await token.inputValue(), 'example-token')
    await portal.keyboard.press('Enter')
    assert.equal(await token.getAttribute('type'), 'password')
  } finally {
    await portal.context().close()
  }
  console.log('PASS keyboard access to masked console and portal inputs')
}
