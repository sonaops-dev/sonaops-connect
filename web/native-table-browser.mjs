import assert from 'node:assert/strict'

export async function checkNativeTable(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 700 } })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const json = path.endsWith('/session')
        ? { role: 'admin', email: 'admin@example.test' }
        : path.endsWith('/targets')
          ? [{ id: 'target-1', key: 'target', url: 'https://example.test', enabled: true }]
          : path.endsWith('/deliveries')
            ? [
                {
                  id: 'delivery-1',
                  event_id: 'long-event-123456789',
                  state: 'failed',
                  attempts: 1,
                  replays: 0,
                },
              ]
            : []
      return route.fulfill({ json })
    })
    await page.goto(origin + '/#webhook-delivery')
    const region = page.getByRole('region', { name: 'Scrollable table', exact: true })
    await region.waitFor()
    await region.focus()
    await page.keyboard.press('ArrowRight')
    await page.waitForFunction(() => document.querySelector('.table-wrap')?.scrollLeft > 0)
    assert.equal(await region.evaluate((element) => element === document.activeElement), true)
    await page.setViewportSize({ width: 1366, height: 900 })
    await region.waitFor({ state: 'detached' })
    const table = page.locator('.table-wrap')
    assert.equal(await table.getAttribute('tabindex'), null)
    console.log('PASS native table keyboard scrolling and responsive focus')
  } finally {
    await page.context().close()
  }
}
