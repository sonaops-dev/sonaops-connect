import assert from 'node:assert/strict'

export async function checkCollapsedNavigation(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1280, height: 800 } })
    try {
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        return route.fulfill({
          json: path === '/manage/session' ? { role, email: 'user@example.test' } : [],
        })
      })
      await page.goto(origin + '/#overview')
      await page.getByRole('button', { name: 'Collapse navigation', exact: true }).click()
      assert.equal(await page.locator('.workspace-collapsed').count(), 1)
      const icon = page.locator('.sidebar .arco-menu-item').nth(1)
      const iconDestination = await icon.locator('a').getAttribute('href')
      await icon.locator('.arco-menu-icon').click()
      await page.waitForFunction((hash) => location.hash === hash, iconDestination)
      assert.equal(await page.locator('.workspace-collapsed').count(), 1)
      const links = page.locator('.sidebar a[href]')
      const target = links.last()
      const expected = await target.getAttribute('href')
      const name = await target.innerText()
      assert.ok(name.trim(), 'Collapsed icons retain an accessible link name')
      await page.getByRole('button', { name: 'Expand navigation', exact: true }).focus()
      await page.keyboard.press('Shift+Tab')
      await page.getByRole('button', { name: 'Collapse navigation', exact: true }).waitFor()
      assert.equal(await target.evaluate((el) => el === document.activeElement), true)
      const visibility = await target.evaluate((el) => {
        const rect = el.getBoundingClientRect()
        const sidebar = el.closest('.sidebar').getBoundingClientRect()
        return {
          opacity: getComputedStyle(el.parentElement).opacity,
          outline: getComputedStyle(el).outlineStyle,
          inside: rect.left >= sidebar.left && rect.right <= sidebar.right,
        }
      })
      assert.equal(visibility.opacity, '1')
      assert.notEqual(visibility.outline, 'none')
      assert.equal(visibility.inside, true)
      await page.keyboard.press('Enter')
      await page.waitForFunction((hash) => location.hash === hash, expected)
      await page.setViewportSize({ width: 375, height: 812 })
      const open = page.getByRole('button', { name: 'Open navigation', exact: true })
      await open.click()
      await page.getByRole('button', { name: 'Close navigation', exact: true }).waitFor()
      await page.keyboard.press('Escape')
      assert.equal(await open.evaluate((el) => document.activeElement === el), true)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS collapsed keyboard navigation reveals focused links in both applications')
}
