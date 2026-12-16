import assert from 'node:assert/strict'

export async function checkConsoleSecretRecovery(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  const client = {
    id: 'client-1',
    client_id: 'client-id',
    name: 'Example',
    description: '',
    enabled: true,
    allow_rest: true,
    allow_mcp: false,
    scopes: [],
    allowed_cidrs: [],
    requests_per_minute: 600,
  }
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
  let clientPosts = 0
  let keyPosts = 0
  let failClientRefresh = false
  let failUpstreamRefresh = false
  let pending = false
  await page.route('**/manage/**', async (route) => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (path === '/manage/session')
      return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
    if (path === '/manage/admin/management-clients') return route.fulfill({ json: [client] })
    if (path === '/manage/admin/management-scopes') return route.fulfill({ json: [] })
    if (path === '/manage/admin/management-endpoints')
      return route.fulfill({ json: { origin: 'https://example.test' } })
    if (path === '/manage/admin/management-clients/client-1/credentials') {
      if (req.method() === 'POST') {
        clientPosts++
        if (clientPosts === 1) return route.fulfill({ status: 409, json: { message: 'Conflict' } })
        failClientRefresh = true
        return route.abort()
      }
      if (failClientRefresh) return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
      return route.fulfill({
        json:
          clientPosts > 1
            ? [
                {
                  id: 'unknown-credential',
                  created_at: '2025-01-01T00:00:00Z',
                  expires_at: '2030-01-01T00:00:00Z',
                },
              ]
            : [],
      })
    }
    if (path === '/manage/admin/upstreams/upstream-1/credentials' && req.method() === 'POST') {
      keyPosts++
      if (keyPosts === 1) return route.fulfill({ status: 409, json: { message: 'Conflict' } })
      pending = true
      failUpstreamRefresh = true
      return route.abort()
    }
    if (path === '/manage/admin/upstreams/upstream-1/credentials/staged-key/discard') {
      pending = false
      return route.fulfill({ status: 204 })
    }
    if (path === '/manage/admin/upstreams') {
      if (failUpstreamRefresh)
        return route.fulfill({
          status: failUpstreamRefresh === true ? 503 : failUpstreamRefresh,
          json: { message: 'Unavailable' },
        })
      return route.fulfill({
        json: [{ ...upstream, ...(pending ? { pending_credential_id: 'staged-key' } : {}) }],
      })
    }
    if (path === '/manage/admin/gateway-status')
      return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
    return route.fulfill({ json: [] })
  })
  try {
    await page.goto(origin + '/#management-clients')
    await page.getByRole('button', { name: 'Credentials', exact: true }).click()
    let dialog = page.getByRole('dialog', { name: 'Credentials for Example' })
    const issue = dialog.getByRole('button', { name: 'Issue credential', exact: true })
    await issue.click()
    await dialog.getByText('Conflict', { exact: true }).waitFor()
    assert.equal(await dialog.getByText(/may have been issued/).count(), 0)
    await issue.click()
    await dialog.getByText(/may have been issued/).waitFor()
    await dialog.getByText(/Could not refresh the current state/).waitFor()
    assert.equal(await issue.isDisabled(), true)
    assert.equal(await dialog.getByRole('button', { name: 'I have checked' }).isDisabled(), true)
    failClientRefresh = false
    await dialog.getByRole('button', { name: 'Retry refresh' }).click()
    await dialog.getByText('unknown-credential', { exact: true }).waitFor()
    await dialog.getByRole('button', { name: 'I have checked' }).click()
    assert.equal(await issue.isDisabled(), false)
    await dialog.getByRole('button', { name: 'Close', exact: true }).click()
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: 'Manage', exact: true }).first().click()
    await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
    dialog = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
    await dialog.getByRole('button', { name: 'Generate signing key' }).click()
    await dialog.getByText('Conflict', { exact: true }).waitFor()
    assert.equal(await dialog.getByText(/may have been staged/).count(), 0)
    await dialog.getByRole('button', { name: 'Generate signing key' }).click()
    await dialog.getByText(/may have been staged/).waitFor()
    await dialog.getByText(/Could not refresh the current state/).waitFor()
    failUpstreamRefresh = 401
    await dialog.getByRole('button', { name: 'Retry refresh' }).click()
    await dialog.getByText('Origin', { exact: true }).waitFor({ state: 'hidden' })
    failUpstreamRefresh = false
    await dialog.getByRole('button', { name: 'Retry refresh' }).click()
    await dialog.getByText('staged-key', { exact: true }).waitFor()
    assert.equal(await dialog.getByRole('button', { name: 'Activate key' }).isDisabled(), true)
    await dialog.getByRole('button', { name: 'Discard staged key' }).click()
    await page
      .getByRole('dialog', { name: 'Discard staged signing key', exact: true })
      .getByRole('button', { name: 'Confirm discard', exact: true })
      .click()
    await dialog.getByRole('button', { name: 'I have checked' }).click()
    assert.equal(
      await dialog.getByRole('button', { name: 'Generate signing key' }).isDisabled(),
      false,
    )
    console.log('PASS management and upstream signing key unknown outcome recovery')
  } finally {
    await page.context().close()
  }
}
