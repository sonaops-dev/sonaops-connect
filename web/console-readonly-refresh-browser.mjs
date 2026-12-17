import assert from 'node:assert/strict'

export async function checkConsoleReadonlyRefresh(browser, origin) {
  for (const area of ['overview', 'audit']) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 375, height: 812 } })
    page.setDefaultTimeout(10000)
    const record = {
      actor: 'admin@example.test',
      action: 'resource.updated',
      subject: 'example',
      occurred_at: '2025-01-01T00:00:00Z',
    }
    let attempt = 0
    let releases = []
    let starts = []
    function defer() {
      let resolve
      const promise = new Promise((done) => {
        resolve = done
      })
      return { promise, resolve }
    }
    const first = defer(),
      second = defer()
    releases = [first, second]
    starts = [defer(), defer()]
    try {
      await page.route('**/manage/**', async (route) => {
        const path = new URL(route.request().url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (path === '/manage/admin/' + area) {
          attempt++
          if (attempt === 2 || attempt === 4) {
            const i = attempt === 2 ? 0 : 1
            starts[i].resolve()
            await releases[i].promise
            return route.fulfill({
              status: attempt === 2 ? 503 : 403,
              json: { message: attempt === 2 ? 'Unavailable' : 'Forbidden' },
            })
          }
          if (attempt === 6)
            return route.fulfill({ status: 401, json: { message: 'Unauthorized' } })
          return route.fulfill({
            json:
              area === 'audit'
                ? [record]
                : {
                    apis: 2,
                    applications: 1,
                    developers: 1,
                    calls: 4,
                    errors: 0,
                    active_version: 1,
                  },
          })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#' + area)
      const marker =
        area === 'audit'
          ? page.getByText('resource.updated', { exact: true })
          : page.getByText('Request activity', { exact: true })
      await marker.waitFor()
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await starts[0].promise
      assert.equal(await marker.isVisible(), true)
      first.resolve()
      await page.getByRole('alert').waitFor()
      assert.equal(await marker.isVisible(), true)
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByRole('alert').waitFor({ state: 'detached' })
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await starts[1].promise
      if (area === 'audit') {
        await page.getByRole('button', { name: /^View details: resource\.updated / }).click()
        await page.getByRole('dialog', { name: 'Audit event details', exact: true }).waitFor()
      }
      second.resolve()
      await page.getByRole('alert').waitFor()
      assert.equal(await marker.isVisible(), false)
      if (area === 'audit')
        assert.equal(await page.getByRole('dialog', { name: 'Audit event details' }).count(), 0)
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await marker.waitFor()
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
      assert.equal(await marker.isVisible(), false)
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await marker.waitFor()
    } finally {
      releases.forEach((item) => item.resolve())
      await page.context().close()
    }
  }
  console.log('PASS console overview and audit preserve snapshots and hide data on lost access')
}
