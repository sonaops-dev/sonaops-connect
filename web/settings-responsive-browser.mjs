import assert from 'node:assert/strict'

export async function checkSettingsResponsive(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 800, height: 900 } })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/settings')
        return route.fulfill({
          json: {
            title: 'Sonaops Connect',
            support_email: 'admin@example.test',
            session_minutes: 60,
            token_seconds: 300,
            default_timeout_ms: 1000,
            default_rate_per_minute: 100,
            default_breaker_failures: 5,
            default_breaker_cooldown_ms: 1000,
            max_streams_per_application: 10,
            max_streams_per_api: 10,
            max_streams_per_upstream: 10,
            max_streams_per_instance: 10,
            call_retention_days: 30,
            audit_retention_days: 30,
          },
        })
      if (path === '/manage/admin/gateway-status')
        return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
      return route.fulfill({ json: {} })
    })
    await page.goto(origin + '/#settings')
    await page.getByLabel('Platform name', { exact: true }).waitFor()
    for (const [width, expectedColumns] of [
      [320, 1],
      [800, 1],
      [1440, 2],
    ]) {
      await page.setViewportSize({ width, height: 900 })
      const layout = await page.locator('.settings-shell').evaluate((element) => ({
        columns: getComputedStyle(element).gridTemplateColumns.split(' ').length,
        viewport: innerWidth,
        document: document.documentElement.scrollWidth,
        clipped: [...element.querySelectorAll('.settings-navigation a')].some(
          (link) => link.scrollWidth > link.clientWidth + 1,
        ),
      }))
      assert.equal(layout.columns, expectedColumns, `settings layout at ${width}px`)
      assert.equal(layout.document, layout.viewport, `page overflow at ${width}px`)
      assert.equal(layout.clipped, false, `navigation text clipped at ${width}px`)
    }
    await page.setViewportSize({ width: 800, height: 900 })
    const link = page.getByRole('link', { name: 'Gateway status', exact: true })
    await link.focus()
    await page.keyboard.press('Enter')
    await page.waitForFunction(() => {
      const box = document.getElementById('settings-gateway')?.getBoundingClientRect()
      return box && box.top >= 0 && box.top < innerHeight
    })
    console.log('PASS settings navigation and fields adapt to available content width')
  } finally {
    await page.context().close()
  }
}
