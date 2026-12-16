import assert from 'node:assert/strict'

export async function checkReducedMotion(browser, origin) {
  const page = await browser.newPage({
    locale: 'en-US',
    reducedMotion: 'reduce',
    viewport: { width: 320, height: 720 },
  })
  let releaseDevelopers
  try {
    await page.addInitScript(() => {
      const original = Element.prototype.scrollBy
      Element.prototype.scrollBy = function (options) {
        window.lastTableScrollBehavior = options.behavior
        return original.call(this, options)
      }
    })
    await page.route('**/manage/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/developers') {
        await new Promise((resolve) => {
          releaseDevelopers = resolve
        })
        return route.fulfill({
          json: [
            {
              id: '1',
              name: 'Integration partner',
              email: 'developer@example.test',
              kind: 'organization',
              enabled: true,
              account_enabled: true,
              api_ids: [],
              application_count: 0,
            },
          ],
        })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#developers')
    const loading = page.getByRole('status').filter({ hasText: 'Loading' })
    await loading.waitFor()
    const spinner = loading.locator('.arco-icon-loading')
    await spinner.waitFor()
    assert.ok(
      parseFloat(await spinner.evaluate((el) => getComputedStyle(el).animationDuration)) < 0.001,
    )
    await page.emulateMedia({ reducedMotion: 'no-preference' })
    assert.ok(
      parseFloat(await spinner.evaluate((el) => getComputedStyle(el).animationDuration)) >= 1,
    )
    await page.emulateMedia({ reducedMotion: 'reduce' })
    releaseDevelopers()
    await page.getByText('Integration partner', { exact: true }).waitFor()
    await page.getByRole('button', { name: 'Create developer', exact: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Create developer', exact: true })
    await dialog.waitFor()
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await dialog.waitFor({ state: 'detached' })
    await page.getByRole('button', { name: 'Scroll right', exact: true }).click()
    assert.equal(await page.evaluate(() => window.lastTableScrollBehavior), 'auto')
    await page.emulateMedia({ reducedMotion: 'no-preference' })
    await page.getByRole('button', { name: 'Scroll left', exact: true }).click()
    assert.equal(await page.evaluate(() => window.lastTableScrollBehavior), 'smooth')
    console.log(
      'PASS reduced motion respects live system preference for loading and table navigation',
    )
  } finally {
    releaseDevelopers?.()
    await page.context().close()
  }
}
