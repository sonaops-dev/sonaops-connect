import assert from 'node:assert/strict'

export async function checkUpstreamPendingSecret(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const upstream = {
    id: 'up1',
    identifier: 'origin',
    name: 'Origin',
    host: 'example.test',
    port: 443,
    scheme: 'https',
    enabled: true,
    published: false,
    published_config: null,
    caller_identity: { type: 'signed_jwt' },
    authentication: { type: 'none' },
    referenced_apis: [],
    has_active_credential: false,
    allow_cidrs: [],
  }
  let unavailable = false
  let calls = 0
  try {
    await page.route('**/manage/**', (route) => {
      const req = route.request()
      const path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/upstreams/up1/credentials' && req.method() === 'POST') {
        calls++
        upstream.pending_credential_id = 'new-key'
        return route.fulfill({ json: { id: 'new-key', secret: 'example-secret' } })
      }
      if (path === '/manage/admin/upstreams')
        return unavailable
          ? route.fulfill({ status: 401, json: { message: 'Unauthorized' } })
          : route.fulfill({ json: [upstream] })
      if (path.endsWith('/gateway-status'))
        return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
      if (req.method() !== 'GET') calls++
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: 'Manage', exact: true }).click()
    await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
    const secret = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
    await secret.getByRole('button', { name: 'Generate signing key', exact: true }).click()
    await secret.getByText('example-secret', { exact: true }).waitFor()
    await secret.getByRole('button', { name: 'Activate key', exact: true }).click()
    const warning = page.getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    await warning.getByRole('button', { name: 'Continue', exact: true }).waitFor()
    unavailable = true
    page.once('dialog', (dialog) => dialog.accept())
    await page.getByLabel('Refresh', { exact: true }).evaluate((button) => button.click())
    await warning.getByText(/Data is updating or may be out of date/).waitFor()
    const proceed = warning.getByRole('button', { name: 'Continue', exact: true })
    assert.equal(await proceed.isDisabled(), true)
    await proceed.evaluate((button) => button.click())
    assert.equal(calls, 1)
    await warning.getByRole('button', { name: 'Cancel', exact: true }).click()
    await secret.getByText('example-secret', { exact: true }).waitFor()
    await secret.getByRole('button', { name: 'Close', exact: true }).click()
    await warning.getByRole('button', { name: 'Continue', exact: true }).click()
    await secret.waitFor({ state: 'hidden' })
    assert.equal(calls, 1)
    console.log('PASS blocked signing activation preserves one-time secret')
  } finally {
    await page.context().close()
  }
}
