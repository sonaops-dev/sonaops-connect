import assert from 'node:assert/strict'

export async function checkCatalogLongContent(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 800 } })
  const name = 'LongResourceName'.repeat(8)
  const group = 'LongGroupName'.repeat(8)
  const path = '/api/' + 'long_path_segment'.repeat(15)
  const description = 'LongDescription'.repeat(16)
  try {
    await page.route('**/manage/**', (route) => {
      const pathname = new URL(route.request().url()).pathname
      if (pathname === '/manage/session')
        return route.fulfill({ json: { role: 'developer', email: 'dev@example.test' } })
      if (pathname === '/manage/portal/catalog')
        return route.fulfill({
          json: [
            {
              id: 'api-1',
              name,
              group_id: 'group',
              group,
              method: 'GET',
              path,
              description,
              public_request: { format: 'none' },
              public_response: { mode: 'single', format: 'json', status: 200 },
              error_responses: [],
            },
          ],
        })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#catalog')
    const heading = page.getByRole('heading', { name, exact: true })
    await heading.waitFor()
    for (const width of [320, 800, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      const measurements = await page.evaluate(() => {
        const menu = document.querySelector('.catalog-menu-item')
        const method = menu.querySelector('.arco-tag')
        const documentArea = document.querySelector('.catalog-document')
        const heading = documentArea.querySelector('h2')
        const endpoint = documentArea.querySelector('.endpoint code')
        return {
          viewport: innerWidth,
          pageWidth: document.documentElement.scrollWidth,
          headingWidth: heading.getBoundingClientRect().width,
          headingContent: heading.scrollWidth,
          endpointWidth: endpoint.getBoundingClientRect().width,
          endpointContent: endpoint.scrollWidth,
          methodWidth: method.getBoundingClientRect().width,
          methodContent: method.scrollWidth,
          menuWidth: menu.getBoundingClientRect().width,
          menuContent: menu.scrollWidth,
        }
      })
      assert.equal(measurements.pageWidth, measurements.viewport, `page overflows at ${width}px`)
      assert.ok(
        measurements.headingWidth + 1 >= measurements.headingContent,
        `heading clips at ${width}px`,
      )
      assert.ok(
        measurements.endpointWidth + 1 >= measurements.endpointContent,
        `endpoint clips at ${width}px`,
      )
      assert.ok(
        measurements.menuWidth + 1 >= measurements.menuContent,
        `navigation clips at ${width}px`,
      )
      assert.ok(
        measurements.methodWidth + 1 >= measurements.methodContent,
        `method clips at ${width}px`,
      )
      assert.equal(await heading.textContent(), name)
      assert.equal(await page.locator('.catalog-document .endpoint code').textContent(), path)
      assert.equal(await page.getByText(description, { exact: true }).count(), 1)
    }
    console.log('PASS catalog keeps long API names, paths and navigation readable at narrow widths')
  } finally {
    await page.context().close()
  }
}
