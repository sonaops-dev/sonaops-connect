import assert from 'node:assert/strict'

export async function checkResponsiveContent(browser, consoleOrigin, portalOrigin) {
  for (const area of ['console', 'portal', 'catalog']) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 800, height: 900 } })
    try {
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { role: area === 'console' ? 'admin' : 'developer', email: 'user@example.test' },
          })
        if (path === '/manage/admin/overview' || path === '/manage/portal/overview')
          return route.fulfill({
            json: {
              apis: 1,
              applications: 0,
              developers: 0,
              calls: 0,
              errors: 0,
              active_version: 0,
            },
          })
        if (path === '/manage/portal/catalog')
          return route.fulfill({
            json: [
              {
                id: 'api-one',
                name: 'Orders API',
                group_id: 'group',
                group: 'Orders',
                method: 'GET',
                path: '/orders',
                public_request: { format: 'none' },
                public_response: { mode: 'single', format: 'json', status: 200 },
                error_responses: [],
              },
            ],
          })
        return route.fulfill({ json: [] })
      })
      const path = area === 'catalog' ? 'catalog' : 'overview'
      await page.goto((area === 'console' ? consoleOrigin : portalOrigin) + '/#' + path)
      const selector =
        area === 'console'
          ? '.setup-steps'
          : area === 'portal'
            ? '.getting-started'
            : '.catalog-layout'
      await page.locator(selector).waitFor()
      async function columns() {
        return page.locator(selector).evaluate(
          (element) =>
            getComputedStyle(element)
              .gridTemplateColumns.split(' ')
              .filter((size) => parseFloat(size) > 0).length,
        )
      }
      assert.equal(await columns(), area === 'console' ? 2 : 1, `${area} at 800px`)
      await page.setViewportSize({ width: 1440, height: 900 })
      assert.equal(await columns(), area === 'console' ? 3 : 2, `${area} at 1440px`)
      await page.setViewportSize({ width: 375, height: 812 })
      assert.equal(await columns(), 1, `${area} at 375px`)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS responsive layouts adapt to available content width')
}
