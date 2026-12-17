import assert from 'node:assert/strict'

export async function checkAPITableScroll(browser, origin) {
  const page = await browser.newPage({
    locale: 'en-US',
    viewport: { width: 320, height: 700 },
    reducedMotion: 'reduce',
  })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const api = {
        id: 'api-1',
        name: 'Example API',
        method: 'GET',
        path: '/api/example',
        public_request: { format: 'none' },
        public_response: { format: 'json' },
      }
      return route.fulfill({
        json:
          path === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : path === '/manage/admin/apis'
              ? [api]
              : [],
      })
    })
    await page.goto(origin + '/#apis')
    const region = page.getByRole('region', { name: 'Scrollable table', exact: true })
    await region.waitFor()
    const next = page.getByRole('button', { name: 'Scroll right', exact: true })
    assert.equal(await next.getAttribute('aria-controls'), await region.getAttribute('id'))
    await region.focus()
    await page.keyboard.press('ArrowRight')
    await page.waitForFunction(
      () => document.querySelector('.arco-table-content[role="region"]')?.scrollLeft > 0,
    )
    const before = await region.evaluate((element) => element.scrollLeft)
    await next.focus()
    await page.keyboard.press('Enter')
    await page.waitForFunction(
      (previous) =>
        document.querySelector('.arco-table-content[role="region"]')?.scrollLeft > previous,
      before,
    )
    await page.locator('.language-select').selectOption('zh-CN')
    await page.getByRole('region', { name: '可滚动表格', exact: true }).waitFor()
    await page.setViewportSize({ width: 1600, height: 900 })
    await page
      .getByRole('region', { name: '可滚动表格', exact: true })
      .waitFor({ state: 'detached' })
    assert.equal(await page.locator('.arco-table-content').getAttribute('tabindex'), null)
    assert.equal(await page.getByRole('button', { name: '向右滚动', exact: true }).count(), 0)
    console.log('PASS API table exposes keyboard scrolling only when content overflows')
  } finally {
    await page.context().close()
  }
}
