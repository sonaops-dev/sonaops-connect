import assert from 'node:assert/strict'

export async function checkNestedTableScroll(browser, consoleOrigin, portalOrigin) {
  const page = await browser.newPage({
    locale: 'en-US',
    viewport: { width: 320, height: 800 },
    reducedMotion: 'reduce',
  })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({
          json: {
            role: route.request().url().startsWith(portalOrigin) ? 'developer' : 'admin',
            email: 'user@example.test',
          },
        })
      if (path === '/manage/portal/catalog')
        return route.fulfill({
          json: [
            {
              id: 'api-1',
              name: 'Example',
              group_id: 'group',
              group: 'Group',
              method: 'GET',
              path: '/api/example',
              public_request: {
                format: 'none',
                query: { limit: { schema: { type: 'string' }, required: false } },
              },
              public_response: { mode: 'single', format: 'json', status: 200 },
              error_responses: [{ status: 400, code: 'INVALID', message: 'Invalid input' }],
            },
          ],
        })
      return route.fulfill({ json: [] })
    })
    await page.goto(consoleOrigin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Request configuration', { exact: true })
      .click()
    await page
      .locator('#api-request-public')
      .getByRole('button', { name: 'Add query parameter', exact: true })
      .click()
    await page
      .locator('#api-request-public')
      .getByRole('button', { name: 'Add header parameter', exact: true })
      .click()
    const query = page.getByRole('region', {
      name: 'Scrollable table: Public request · Query parameters',
      exact: true,
    })
    const header = page.getByRole('region', {
      name: 'Scrollable table: Public request · Header parameters',
      exact: true,
    })
    await query.waitFor()
    await header.waitFor()
    const right = page.getByRole('button', {
      name: 'Scroll right: Public request · Query parameters',
      exact: true,
    })
    assert.equal(await right.getAttribute('aria-controls'), await query.getAttribute('id'))
    await query.focus()
    await page.keyboard.press('ArrowRight')
    await page.waitForFunction(
      (id) => document.getElementById(id)?.scrollLeft > 0,
      await query.getAttribute('id'),
    )
    assert.equal(await header.evaluate((element) => element.scrollLeft), 0)

    await page.goto(portalOrigin + '/#catalog')
    const parameters = page.getByRole('region', {
      name: 'Scrollable table: Request parameters',
      exact: true,
    })
    const errors = page.getByRole('region', { name: 'Scrollable table: Error codes', exact: true })
    await parameters.waitFor()
    await errors.waitFor()
    const errorRight = page.getByRole('button', { name: 'Scroll right: Error codes', exact: true })
    assert.equal(await errorRight.getAttribute('aria-controls'), await errors.getAttribute('id'))
    await errorRight.focus()
    await page.keyboard.press('Enter')
    await page.waitForFunction(
      (id) => document.getElementById(id)?.scrollLeft > 0,
      await errors.getAttribute('id'),
    )
    assert.equal(await parameters.evaluate((element) => element.scrollLeft), 0)
    await page.locator('.language-select').selectOption('zh-CN')
    await page.getByRole('region', { name: '可滚动表格：请求参数', exact: true }).waitFor()
    await page.getByRole('region', { name: '可滚动表格：错误代码', exact: true }).waitFor()
    await page.setViewportSize({ width: 1600, height: 900 })
    await page
      .getByRole('region', { name: '可滚动表格：请求参数', exact: true })
      .waitFor({ state: 'detached' })
    await page
      .getByRole('region', { name: '可滚动表格：错误代码', exact: true })
      .waitFor({ state: 'detached' })
    console.log('PASS nested request and catalog tables have distinct keyboard scroll controls')
  } finally {
    await page.context().close()
  }
}
