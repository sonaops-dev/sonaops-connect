import assert from 'node:assert/strict'

export async function checkPortalCredentials(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  let failList = true
  let generated = 0
  let completeGeneration
  let notifyStarted
  const generationStarted = new Promise((resolve) => {
    notifyStarted = resolve
  })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const data =
        path === '/manage/session'
          ? { id: 'dev', email: 'dev@example.test', role: 'developer' }
          : path.endsWith('/applications')
            ? [
                {
                  id: 'app-1',
                  developer_id: 'dev',
                  name: 'Example',
                  enabled: true,
                  api_ids: [],
                  ip_allowlist: [],
                  created_at: '2025-01-01T00:00:00Z',
                },
              ]
            : []
      return route.fulfill({ json: data })
    })
    await page.route('**/auth/apps/**', async (route) => {
      if (route.request().method() === 'POST') {
        generated++
        await new Promise((resolve) => {
          completeGeneration = resolve
          notifyStarted()
        })
        return route.fulfill({
          json: { app_key: 'key', app_secret: 'secret-123', credential_id: 'cred-1' },
        })
      }
      if (failList) {
        failList = false
        return route.fulfill({ status: 503, json: { message: 'Temporarily unavailable' } })
      }
      return route.fulfill({
        json: generated ? [{ id: 'cred-1', created_at: '2025-01-01T00:00:00Z' }] : [],
      })
    })
    await page.goto(origin + '/#applications')
    await page.getByRole('button', { name: 'Application credentials', exact: true }).click()
    const credentials = page.getByRole('dialog', { name: 'Application credentials', exact: true })
    await page.getByText('Temporarily unavailable').waitFor()
    assert.equal(await page.getByText('No credentials yet').count(), 0)
    assert.equal(
      await credentials.getByRole('button', { name: 'Generate credential' }).isDisabled(),
      true,
    )
    await credentials.getByRole('button', { name: 'Refresh', exact: true }).click()
    await credentials.getByRole('button', { name: 'Generate credential' }).click()
    await generationStarted
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.waitForFunction(() => location.hash === '#applications')
    assert.equal(
      await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
      }),
      true,
    )
    completeGeneration()
    await page.getByText('secret-123', { exact: true }).waitFor()
    await credentials.getByRole('button', { name: 'Close', exact: true }).click()
    await page
      .getByRole('dialog', { name: 'Leave the new secret?' })
      .getByRole('button', { name: 'Cancel' })
      .click()
    await page.getByText('secret-123', { exact: true }).waitFor()
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.getByText('secret-123', { exact: true }).waitFor()
    await credentials.getByRole('button', { name: 'Close', exact: true }).click()
    await page
      .getByRole('dialog', { name: 'Leave the new secret?' })
      .getByRole('button', { name: 'Continue' })
      .click()
    assert.equal(await page.getByText('secret-123', { exact: true }).count(), 0)
    console.log('PASS portal credential recovery and one-time secret protection')
  } finally {
    await page.context().close()
  }
}
