import assert from 'node:assert/strict'

export async function checkUpstreamAccessRetry(browser, origin) {
  for (const flow of ['drawer', 'issued', 'recovery']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    const upstream = {
      id: 'up1',
      identifier: 'origin',
      name: 'Private origin',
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
    let mode = 'ready'
    let started
    let release
    let hold = new Promise((resolve) => {
      started = resolve
    })
    try {
      await page.addInitScript(() => {
        window.testCopies = []
        Object.defineProperty(navigator, 'clipboard', {
          configurable: true,
          value: { writeText: async (value) => window.testCopies.push(value) },
        })
      })
      await page.route('**/manage/**', async (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (path === '/manage/admin/upstreams/up1/credentials' && req.method() === 'POST') {
          mode = '403'
          return flow === 'recovery'
            ? route.abort('failed')
            : route.fulfill({ json: { id: 'new-key', secret: 'sample-secret' } })
        }
        if (path === '/manage/admin/upstreams') {
          if (mode === 'hold') {
            await new Promise((resolve) => {
              release = resolve
              started()
            })
            return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
          }
          if (mode === '403') return route.fulfill({ status: 403, json: { message: 'Denied' } })
          return route.fulfill({ json: [upstream] })
        }
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#upstreams')
      await page.getByRole('button', { name: 'Manage', exact: true }).click()
      if (flow === 'drawer') {
        await page.getByRole('button', { name: 'Edit draft', exact: true }).click()
        const name = page.getByLabel('Upstream name')
        await name.fill('Preserved draft')
        page.on('dialog', (dialog) => dialog.accept())
        mode = '403'
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await page.getByText('You no longer have permission to view this data.').waitFor()
        await name.waitFor({ state: 'hidden' })
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        mode = 'hold'
        await page
          .getByRole('button', { name: 'Refresh', exact: true })
          .evaluate((button) => button.click())
        await hold
        assert.equal(await name.isVisible(), false)
        release()
        await page.getByText('Unavailable', { exact: true }).waitFor()
        assert.equal(await name.isVisible(), false)
        mode = 'ready'
        await page.getByRole('button', { name: 'Refresh', exact: true }).click()
        await name.waitFor({ state: 'visible' })
        assert.equal(await name.inputValue(), 'Preserved draft')
      } else {
        await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
        const modal = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
        await modal.getByRole('button', { name: 'Generate signing key', exact: true }).click()
        if (flow === 'issued') {
          await modal.getByText('sample-secret', { exact: true }).waitFor()
          await page.getByText('You no longer have permission to view this data.').waitFor()
          await page.waitForFunction(
            () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
          )
          mode = 'hold'
          page.once('dialog', (dialog) => dialog.accept())
          await page
            .getByRole('button', { name: 'Refresh', exact: true })
            .evaluate((button) => button.click())
          await hold
          assert.equal(await modal.getByText('Private origin', { exact: true }).count(), 0)
          await modal.getByRole('button', { name: 'Copy Signing secret', exact: true }).click()
          assert.deepEqual(await page.evaluate(() => window.testCopies), ['sample-secret'])
          release()
          await page.getByText('Unavailable', { exact: true }).waitFor()
          assert.equal(await modal.getByText('Private origin', { exact: true }).count(), 0)
          await modal.getByText('sample-secret', { exact: true }).waitFor()
          await modal.getByRole('button', { name: 'Close', exact: true }).click()
          await page
            .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
            .getByRole('button', { name: 'Continue', exact: true })
            .click()
        } else {
          await modal.getByText(/Could not refresh/).waitFor()
          assert.equal(await modal.getByText('Private origin', { exact: true }).count(), 0)
          mode = 'hold'
          await modal.getByRole('button', { name: 'Retry refresh', exact: true }).click()
          await hold
          assert.equal(await modal.getByText('Private origin', { exact: true }).count(), 0)
          release()
          await modal.getByText('Unavailable', { exact: false }).waitFor()
          assert.equal(await modal.getByText('Private origin', { exact: true }).count(), 0)
          mode = 'ready'
          await modal.getByRole('button', { name: 'Retry refresh', exact: true }).click()
          await modal.getByText('Private origin', { exact: true }).waitFor()
        }
      }
    } finally {
      release?.()
      await page.context().close()
    }
  }
  console.log('PASS upstream access loss remains restricted through failed retries')
}
