import assert from 'node:assert/strict'

export async function checkSigningSecret(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1280, height: 800 } })
  let release
  let markStarted
  const started = new Promise((resolve) => {
    markStarted = resolve
  })
  const upstream = {
    id: 'upstream-1',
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
  await page.route('**/manage/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path === '/manage/session')
      return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
    if (path === '/manage/admin/upstreams/upstream-1/credentials' && req.method() === 'POST') {
      await new Promise((resolve) => {
        release = resolve
        markStarted()
      })
      return route.fulfill({ json: { id: 'new-key', secret: 'sensitive-example' } })
    }
    if (path === '/manage/admin/upstreams') return route.fulfill({ json: [upstream] })
    if (path === '/manage/admin/gateway-status')
      return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
    return route.fulfill({ json: [] })
  })
  try {
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: 'Manage', exact: true }).first().click()
    await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
    await page.getByRole('button', { name: 'Generate signing key', exact: true }).click()
    await started
    await page.evaluate(() => {
      location.hash = '#overview'
    })
    await page.waitForFunction(() => location.hash === '#upstreams')
    assert.equal(
      await page.evaluate(() =>
        window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
      ),
      false,
    )
    release()
    await page.getByText('sensitive-example', { exact: true }).waitFor()
    await page.getByRole('button', { name: 'Activate key', exact: true }).click()
    let warning = page.getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    await warning.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByText('sensitive-example', { exact: true }).waitFor()
    await page.getByRole('button', { name: 'Activate key', exact: true }).click()
    warning = page.getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    await warning.getByRole('button', { name: 'Continue', exact: true }).click()
    await page
      .getByRole('dialog', { name: 'Activate signing key', exact: true })
      .getByText('new-key', { exact: true })
      .waitFor()
    console.log('PASS upstream signing secret protection during generation and activation')
  } finally {
    release?.()
    await page.context().close()
  }
}
