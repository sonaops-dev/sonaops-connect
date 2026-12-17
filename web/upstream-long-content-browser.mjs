import assert from 'node:assert/strict'

export async function checkUpstreamLongContent(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 700 } })
  const name = 'A'.repeat(120)
  const upstream = {
    id: 'up1',
    identifier: 'identifier'.repeat(6),
    name,
    description: 'description'.repeat(30),
    host: 'example.test',
    port: 443,
    scheme: 'https',
    enabled: true,
    published: false,
    published_config: null,
    caller_identity: { type: 'signed_jwt' },
    authentication: { type: 'none' },
    referenced_apis: [],
    has_active_credential: false,
    allow_cidrs: [],
  }
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      return route.fulfill({
        json:
          path === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : path === '/manage/admin/upstreams'
              ? [upstream]
              : [],
      })
    })
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: /^Manage / }).click()
    const summary = page.locator('.upstream-summary')
    const title = summary.getByRole('heading', { name, exact: true })
    await title.waitFor()
    for (const width of [320, 800, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      for (const language of ['en', 'zh-CN']) {
        await page.locator('.language-select').selectOption(language)
        const layout = await summary.evaluate((element) => {
          const title = element.querySelector('h2')
          const titleBounds = title.getBoundingClientRect()
          const box = element.getBoundingClientRect()
          const description = element.querySelector('.panel-title p:last-child')
          return {
            documentWidth: document.documentElement.scrollWidth,
            viewport: innerWidth,
            titleWidth: titleBounds.width,
            titleScrollWidth: title.scrollWidth,
            boxRight: box.right,
            titleRight: titleBounds.right,
            descriptionWidth: description.getBoundingClientRect().width,
            descriptionScrollWidth: description.scrollWidth,
          }
        })
        assert.equal(layout.documentWidth, layout.viewport)
        assert.ok(layout.titleRight <= layout.boxRight + 1, `${width}px title extends outside card`)
        assert.ok(layout.titleScrollWidth <= layout.titleWidth + 1, `${width}px title is clipped`)
        assert.ok(
          layout.descriptionScrollWidth <= layout.descriptionWidth + 1,
          `${width}px description is clipped`,
        )
      }
    }
    await page.locator('.language-select').selectOption('en')
    await summary.getByRole('button', { name: 'Edit draft', exact: true }).click()
    await page.getByRole('dialog', { name: 'Edit upstream draft', exact: true }).waitFor()
    console.log('PASS upstream details wrap long names and retain usable actions')
  } finally {
    await page.context().close()
  }
}
