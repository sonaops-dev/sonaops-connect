import assert from 'node:assert/strict'

export async function checkDataTable(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 720 } })
  try {
    const developers = Array.from({ length: 12 }, (_, index) => ({
      id: String(index),
      name: `Integration partner ${String(index + 1).padStart(2, '0')}`,
      email: `integration-team-${index}@example-test-company.com`,
      kind: 'organization',
      enabled: true,
      account_enabled: true,
      must_change_password: false,
      api_ids: [],
      application_count: 0,
    }))
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      return route.fulfill({
        json:
          path === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : path === '/manage/admin/developers'
              ? developers
              : [],
      })
    })
    await page.goto(origin + '/#developers')
    await page.getByText('Integration partner 01', { exact: true }).waitFor()
    const region = page.getByRole('region', { name: 'Scrollable table', exact: true })
    await region.waitFor()
    const forward = page.getByRole('button', { name: 'Scroll right', exact: true })
    while ((await forward.getAttribute('aria-disabled')) !== 'true') {
      const before = await region.evaluate((node) => node.scrollLeft)
      await forward.focus()
      await page.keyboard.press('Enter')
      await page.waitForFunction(
        ({ before }) => {
          const node = document.querySelector('.arco-table-content[role=region]')
          return node && node.scrollLeft > before
        },
        { before },
      )
      await page.waitForTimeout(400)
    }
    assert.equal(await forward.evaluate((node) => document.activeElement === node), true)
    const action = page.getByRole('button', { name: /^Manage developer / }).first()
    assert.equal(
      await action.evaluate((el) => {
        const r = el.getBoundingClientRect()
        return r.left >= 0 && r.right <= innerWidth
      }),
      true,
    )
    const next = page.getByRole('button', { name: 'Next page', exact: true })
    await next.focus()
    await page.keyboard.press('Enter')
    await page.getByText('Integration partner 11', { exact: true }).waitFor()
    await page.getByText('Page 2 of 2 · 12 items', { exact: true }).waitFor()
    await page.getByLabel('Filter this list').fill('partner 12')
    await page.getByText('Integration partner 12', { exact: true }).waitFor()
    await page.getByLabel('Filter this list').fill('')
    await page.getByText('Page 1 of 2 · 12 items', { exact: true }).waitFor()
    await next.focus()
    await page.keyboard.press('Enter')
    await page.getByText('Page 2 of 2 · 12 items', { exact: true }).waitFor()
    await page.getByRole('button', { name: 'Previous page', exact: true }).focus()
    await page.keyboard.press('Enter')
    await page.getByText('Integration partner 01', { exact: true }).waitFor()
    await page.getByLabel('Rows per page').selectOption('20')
    await page.getByText('Integration partner 12', { exact: true }).waitFor()
    await page.getByLabel('Filter this list').fill('partner 12')
    await page.getByText('Integration partner 12', { exact: true }).waitFor()
    await page.setViewportSize({ width: 375, height: 812 })
    await page.getByRole('button', { name: 'Switch to dark theme', exact: true }).click()
    assert.equal(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      true,
    )
    await page.getByText('More columns are available horizontally.', { exact: true }).waitFor()
    await page.setViewportSize({ width: 1366, height: 900 })
    await page
      .getByRole('button', { name: 'Scroll right', exact: true })
      .waitFor({ state: 'detached' })
    assert.equal(await page.locator('.arco-table-content').getAttribute('tabindex'), null)
    console.log('PASS data table horizontal navigation and keyboard pagination')
  } finally {
    await page.context().close()
  }
}
