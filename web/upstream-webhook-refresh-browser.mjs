import assert from 'node:assert/strict'

export async function checkUpstreamWebhookRefresh(browser, origin) {
  for (const flow of ['upstreams', 'webhook-delivery']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let fail = false
    let writes = 0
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
    const target = {
      id: 't1',
      key: 'example',
      url: 'https://example.test/hook',
      enabled: true,
      rotated_at: '',
    }
    try {
      await page.addInitScript(() => {
        window.testCopies = []
        Object.defineProperty(navigator, 'clipboard', {
          configurable: true,
          value: { writeText: async (value) => window.testCopies.push(value) },
        })
      })
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (path === '/manage/admin/upstreams/up1/credentials' && req.method() === 'POST') {
          writes++
          fail = 401
          return route.fulfill({ json: { id: 'new-key', secret: 'sample-signing-secret' } })
        }
        if (
          path === '/manage/admin/upstreams' ||
          path === '/manage/admin/webhook-delivery/targets'
        ) {
          if (req.method() !== 'GET') {
            writes++
            fail = 401
            return route.fulfill({
              json: { target: { ...target, key: 'new-dest' }, secret: 'webhook-example-secret' },
            })
          }
          if (fail)
            return route.fulfill({
              status: typeof fail === 'number' ? fail : 503,
              json: { message: 'Unavailable' },
            })
          return route.fulfill({ json: path.endsWith('upstreams') ? [upstream] : [target] })
        }
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        if (req.method() !== 'GET') {
          writes++
          return route.fulfill({ json: {} })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#' + flow)
      if (flow === 'upstreams') {
        await page.getByRole('button', { name: /^Manage / }).click()
        await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
        const modal = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
        fail = true
        const staleResponse = page.waitForResponse(
          (response) => new URL(response.url()).pathname === '/manage/admin/upstreams',
        )
        await page.getByLabel('Refresh', { exact: true }).evaluate((button) => button.click())
        assert.equal((await staleResponse).status(), 503)
        await modal.getByText(/Data is updating or may be out of date/).waitFor()
        assert.equal(
          await modal
            .getByRole('button', { name: 'Generate signing key', exact: true })
            .isDisabled(),
          true,
        )
        assert.equal(writes, 0)
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        fail = 401
        const deniedResponse = page.waitForResponse(
          (response) => new URL(response.url()).pathname === '/manage/admin/upstreams',
        )
        await page.getByLabel('Refresh', { exact: true }).evaluate((button) => button.click())
        assert.equal((await deniedResponse).status(), 401)
        await modal.waitFor({ state: 'hidden' })
        fail = false
        await page.getByLabel('Refresh', { exact: true }).click()
        await modal.waitFor({ state: 'visible' })
        await modal.getByRole('button', { name: 'Generate signing key', exact: true }).click()
        await modal.getByText('sample-signing-secret', { exact: true }).waitFor()
        await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
        assert.equal(await modal.getByText('Origin', { exact: true }).count(), 0)
        await modal.getByRole('button', { name: 'Copy Signing secret', exact: true }).click()
        assert.deepEqual(await page.evaluate(() => window.testCopies), ['sample-signing-secret'])
        await modal.getByRole('button', { name: 'Close', exact: true }).click()
        await page
          .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
          .getByRole('button', { name: 'Continue', exact: true })
          .click()
        await modal.waitFor({ state: 'hidden' })
        assert.equal(writes, 1)
      } else {
        const id = page.getByLabel('Event ID', { exact: true })
        await id.fill('my-event')
        await page.getByLabel('Event JSON', { exact: true }).fill('{"value":1}')
        fail = true
        const staleResponse = page.waitForResponse(
          (response) =>
            new URL(response.url()).pathname === '/manage/admin/webhook-delivery/targets',
        )
        page.once('dialog', (dialog) => dialog.accept())
        await page.getByLabel('Refresh', { exact: true }).click()
        assert.equal((await staleResponse).status(), 503)
        await page.getByText(/Data is updating or may be out of date/).waitFor()
        assert.equal(await id.inputValue(), 'my-event')
        assert.equal(
          await page.getByRole('button', { name: 'Queue event', exact: true }).isDisabled(),
          true,
        )
        assert.equal(writes, 0)
        fail = 403
        page.once('dialog', (dialog) => dialog.accept())
        await page.getByLabel('Refresh', { exact: true }).click()
        await id.waitFor({ state: 'hidden' })
        fail = false
        page.once('dialog', (dialog) => dialog.accept())
        await page.getByLabel('Refresh', { exact: true }).click()
        await id.waitFor({ state: 'visible' })
        assert.equal(await id.inputValue(), 'my-event')
        await page.getByRole('button', { name: 'Add destination', exact: true }).click()
        const create = page.getByRole('dialog', { name: 'Add destination', exact: true })
        await create.getByLabel('Destination key').fill('new-dest')
        await create.getByLabel('Destination HTTPS URL').fill('https://example.test/new')
        page.once('dialog', (dialog) => dialog.accept())
        await create.getByRole('button', { name: 'Add destination', exact: true }).click()
        const secret = page.getByRole('dialog', { name: 'Webhook signing secret', exact: true })
        await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
        await secret
          .getByRole('button', { name: 'Copy Webhook signing secret', exact: true })
          .click()
        assert.deepEqual(await page.evaluate(() => window.testCopies), ['webhook-example-secret'])
        await secret.getByRole('button', { name: 'Close', exact: true }).click()
        await page
          .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
          .getByRole('button', { name: 'Continue', exact: true })
          .click()
        await secret.waitFor({ state: 'hidden' })
      }
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS upstream and webhook stale write guards')
}
