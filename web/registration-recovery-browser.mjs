import assert from 'node:assert/strict'

export async function checkRegistrationRecovery(browser, origin) {
  for (const flow of ['webhook-create', 'webhook-rotate', 'upstream-create']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    const webhook = flow.startsWith('webhook')
    const target = {
      id: 'target-id',
      key: 'existing',
      url: 'https://example.test/hook',
      enabled: true,
      rotated_at: '2025-01-01T00:00:00Z',
    }
    let attempts = 0
    let failRefresh = false
    let listReads = 0
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        const actionPath =
          flow === 'webhook-create'
            ? '/manage/admin/webhook-delivery/targets'
            : flow === 'webhook-rotate'
              ? '/manage/admin/webhook-delivery/targets/existing/rotate'
              : '/manage/admin/upstreams'
        if (path === actionPath && req.method() === 'POST') {
          attempts++
          if (attempts === 1) return route.fulfill({ status: 409, json: { message: 'Conflict' } })
          if (flow !== 'webhook-create') failRefresh = true
          return flow === 'webhook-create'
            ? route.abort('failed')
            : route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        }
        if (
          (path === '/manage/admin/webhook-delivery/targets' ||
            path === '/manage/admin/upstreams') &&
          req.method() === 'GET'
        ) {
          listReads++
          if (failRefresh)
            return route.fulfill({ status: 503, json: { message: 'List unavailable' } })
          return route.fulfill({ json: webhook ? [target] : [] })
        }
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + (webhook ? '/#webhook-delivery' : '/#upstreams'))
      if (flow === 'webhook-create') {
        await page.getByRole('button', { name: 'Add destination', exact: true }).first().click()
        const form = page.getByRole('dialog', { name: 'Add destination', exact: true })
        await form.getByLabel('Destination key').fill('new-target')
        await form.getByLabel('Destination HTTPS URL').fill('https://example.test/new')
        const submit = form.getByRole('button', { name: 'Add destination', exact: true })
        await submit.click()
        await form.getByRole('alert').filter({ hasText: 'Conflict' }).waitFor()
        assert.equal(
          await page.getByRole('dialog', { name: 'Check the webhook destination' }).count(),
          0,
        )
        await submit.click()
        const warning = page.getByRole('dialog', {
          name: 'Check the webhook destination',
          exact: true,
        })
        await warning.getByText('new-target', { exact: true }).waitFor()
        await warning.getByText(/destination may have been created/).waitFor()
        await warning.getByRole('button', { name: 'Close', exact: true }).click()
        assert.equal(await form.getByLabel('Destination key').inputValue(), 'new-target')
        assert.equal(
          await form.getByLabel('Destination HTTPS URL').inputValue(),
          'https://example.test/new',
        )
      } else if (flow === 'webhook-rotate') {
        await page.getByRole('button', { name: 'Rotate signing secret', exact: true }).click()
        const confirm = page.getByRole('dialog', { name: 'Rotate signing secret', exact: true })
        const submit = confirm.getByRole('button', { name: 'Rotate signing secret', exact: true })
        await submit.click()
        await confirm.getByRole('alert').waitFor()
        assert.equal(
          await page.getByRole('dialog', { name: 'Check the webhook destination' }).count(),
          0,
        )
        await submit.click()
        const warning = page.getByRole('dialog', {
          name: 'Check the webhook destination',
          exact: true,
        })
        await warning.getByText(/signing secret may have been rotated/).waitFor()
        await warning.getByText('existing', { exact: true }).waitFor()
        await warning.getByText(/Could not refresh the list/).waitFor()
        failRefresh = false
        await warning.getByRole('button', { name: 'Retry refresh', exact: true }).click()
        await warning.getByText(/Could not refresh the list/).waitFor({ state: 'detached' })
        assert.ok(listReads >= 3)
      } else {
        await page.getByRole('button', { name: 'Register upstream', exact: true }).first().click()
        const form = page.getByRole('dialog', { name: 'Register upstream', exact: true })
        await form.getByLabel('Upstream name').fill('Example origin')
        await form.getByLabel('Upstream identifier').fill('example-origin')
        await form.getByLabel('Service address').fill('https://example.test')
        const submit = form.getByRole('button', { name: 'Register', exact: true })
        await submit.click()
        await form.getByRole('alert').filter({ hasText: 'Conflict' }).waitFor()
        assert.equal(
          await page.getByRole('dialog', { name: 'Check the upstream registration' }).count(),
          0,
        )
        await submit.click()
        const warning = page.getByRole('dialog', {
          name: 'Check the upstream registration',
          exact: true,
        })
        await warning.getByText('Example origin', { exact: true }).waitFor()
        await warning.getByText('example-origin', { exact: true }).waitFor()
        await warning.getByText(/initial signing secret cannot be shown again/).waitFor()
        await warning.getByText(/Could not refresh the list/).waitFor()
        failRefresh = false
        await warning.getByRole('button', { name: 'Retry refresh', exact: true }).click()
        await warning.getByText(/Could not refresh the list/).waitFor({ state: 'detached' })
        assert.ok(listReads >= 3)
        await warning.getByRole('button', { name: 'Close', exact: true }).click()
        assert.equal(await form.getByLabel('Upstream name').inputValue(), 'Example origin')
        assert.equal(await form.getByLabel('Service address').inputValue(), 'https://example.test')
        assert.equal(await page.getByText('Upstream registered', { exact: true }).count(), 0)
      }
      assert.equal(attempts, 2)
      assert.ok(listReads >= 2)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS webhook and upstream registration recover uncertain one-time secrets')
}
