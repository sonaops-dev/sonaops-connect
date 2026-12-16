import assert from 'node:assert/strict'

export async function checkPortalReadonlyRefresh(browser, origin) {
  const api = {
    id: 'api-one',
    name: 'Orders API',
    group_id: 'group',
    group: 'Orders',
    method: 'GET',
    path: '/orders',
    public_request: { format: 'none' },
    public_response: { mode: 'single', format: 'json', status: 200 },
    error_responses: [],
  }
  for (const area of ['catalog', 'overview', 'help']) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 375, height: 812 } })
    page.setDefaultTimeout(10000)
    let attempt = 0
    let release
    let started
    const pending = new Promise((resolve) => {
      release = resolve
    })
    const sent = new Promise((resolve) => {
      started = resolve
    })
    try {
      await page.route('**/*', async (route) => {
        const request = route.request()
        const path = new URL(request.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'developer', email: 'dev@example.test' } })
        const resource =
          area === 'catalog'
            ? '/manage/portal/catalog'
            : area === 'overview'
              ? '/manage/portal/overview'
              : '/.well-known/openid-configuration'
        if (path === resource) {
          attempt++
          if (attempt === 2) {
            started()
            await pending
            return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
          }
          if (attempt === 3) return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
          if (attempt === 5)
            return route.fulfill({ status: 401, json: { message: 'Unauthorized' } })
          if (area === 'catalog') return route.fulfill({ json: [api] })
          if (area === 'overview')
            return route.fulfill({ json: { applications: 1, apis: 1, calls: 4, errors: 0 } })
          return route.fulfill({ json: { token_endpoint: 'https://example.test/oauth/token' } })
        }
        if (path === '/platform')
          return route.fulfill({ json: { title: 'Example', support_email: '' } })
        if (path.startsWith('/manage/')) return route.fulfill({ json: [] })
        return route.continue()
      })
      await page.goto(origin + '/#' + area)
      const marker =
        area === 'catalog'
          ? page.getByRole('heading', { name: 'Orders API', exact: true })
          : area === 'overview'
            ? page.getByText('Quick access', { exact: true })
            : page.getByText('https://example.test/oauth/token', { exact: false })
      await marker.waitFor()
      if (area === 'catalog') await page.getByLabel('Search APIs', { exact: true }).fill('Orders')
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await sent
      if (area !== 'help') assert.equal(await marker.isVisible(), true)
      else
        await page
          .getByText('Refresh to get the current token endpoint before using this command.')
          .waitFor()
      release()
      await page.getByRole('alert').waitFor()
      if (area !== 'help') assert.equal(await marker.isVisible(), true)
      else assert.equal(await marker.count(), 0)
      if (area === 'catalog')
        assert.equal(await page.getByLabel('Search APIs', { exact: true }).inputValue(), 'Orders')
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByRole('alert').waitFor()
      await page.waitForFunction(() =>
        document.querySelector('.page-alert')?.textContent?.includes('Forbidden'),
      )
      assert.equal(await marker.isVisible(), false)
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await marker.waitFor()
      if (area === 'catalog')
        assert.equal(await page.getByLabel('Search APIs', { exact: true }).inputValue(), 'Orders')
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
      assert.equal(await marker.isVisible(), false)
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await marker.waitFor()
      if (area === 'catalog')
        assert.equal(await page.getByLabel('Search APIs', { exact: true }).inputValue(), 'Orders')
    } finally {
      release?.()
      await page.context().close()
    }
  }
  console.log('PASS portal read-only pages retain snapshots and protect stale token endpoints')
}
