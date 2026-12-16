import assert from 'node:assert/strict'

export async function checkAccountMenu(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    for (const width of [1280, 320]) {
      const page = await browser.newPage({ locale: 'en-US', viewport: { width, height: 800 } })
      let logouts = 0
      try {
        await page.route('**/manage/**', (route) =>
          route.fulfill({
            json:
              new URL(route.request().url()).pathname === '/manage/session'
                ? { id: 'user', role, email: 'user@example.test' }
                : [],
          }),
        )
        await page.route('**/auth/logout', (route) => {
          logouts++
          return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        })
        await page.goto(origin + '/#overview')
        const trigger = page.getByRole('button', {
          name: 'Account menu for user@example.test',
          exact: true,
        })
        await trigger.waitFor()
        await trigger.focus()
        await page.keyboard.press('Enter')
        assert.equal(await trigger.getAttribute('aria-expanded'), 'true')
        const signout = page.getByRole('button', { name: 'Sign out', exact: true })
        await signout.waitFor()
        const bounds = await signout.boundingBox()
        assert.ok(bounds && bounds.x >= 0 && bounds.x + bounds.width <= width)
        await page.keyboard.press('Tab')
        assert.equal(await signout.evaluate((el) => document.activeElement === el), true)
        await page.keyboard.press('Escape')
        assert.equal(await trigger.getAttribute('aria-expanded'), 'false')
        assert.equal(await trigger.evaluate((el) => document.activeElement === el), true)
        await page.keyboard.press('Space')
        await page.keyboard.press('Shift+Tab')
        assert.equal(await trigger.getAttribute('aria-expanded'), 'false')
        await trigger.focus()
        await page.keyboard.press('Enter')
        await page.locator('main').click({ position: { x: 5, y: 5 } })
        assert.equal(await trigger.getAttribute('aria-expanded'), 'false')
        await trigger.focus()
        await page.keyboard.press('Space')
        await page.keyboard.press('ArrowDown')
        assert.equal(await signout.evaluate((el) => document.activeElement === el), true)
        await page.keyboard.press('ArrowUp')
        assert.equal(await trigger.evaluate((el) => document.activeElement === el), true)
        await page.keyboard.press('ArrowDown')
        await page.keyboard.press('Enter')
        await page.waitForFunction(
          () =>
            document
              .querySelector('[aria-label="Account menu for user@example.test"]')
              ?.getAttribute('aria-expanded') === 'false',
        )
        assert.equal(logouts, 1)
        assert.equal(await trigger.evaluate((el) => document.activeElement === el), true)
      } finally {
        await page.context().close()
      }
    }
  }
  console.log('PASS account menu keyboard access in console and portal')
}
