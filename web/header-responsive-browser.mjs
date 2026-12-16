import assert from 'node:assert/strict'

export async function checkResponsiveHeader(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    const page = await browser.newPage({ locale: 'en-US' })
    try {
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        return route.fulfill({
          json:
            path === '/manage/session'
              ? { role, email: 'very-long-account-name-for-testing@example.test' }
              : path.endsWith('/overview')
                ? { apis: 0, applications: 0, developers: 0, calls: 0, errors: 0 }
                : [],
        })
      })
      await page.goto(origin + '/#overview')
      await page.getByRole('heading', { name: 'Overview', exact: true }).waitFor()
      for (const width of [320, 701, 800, 920, 921, 1100, 1101, 1440]) {
        await page.setViewportSize({ width, height: 900 })
        for (const language of ['en', 'zh-CN']) {
          const select = page.locator('.topbar .language-select')
          await select.selectOption(language)
          const layout = await page.evaluate(() => {
            const select = document.querySelector('.topbar .language-select')
            const current = document.querySelector('.topbar .arco-breadcrumb-item:last-of-type')
            const breadcrumb = document.querySelector('.topbar .arco-breadcrumb')
            return {
              viewport: innerWidth,
              document: document.documentElement.scrollWidth,
              select: select.getBoundingClientRect().width,
              current: current.getBoundingClientRect().width,
              currentText: current.scrollWidth,
              currentRight: current.getBoundingClientRect().right,
              breadcrumbRight: breadcrumb.getBoundingClientRect().right,
            }
          })
          assert.equal(layout.document, layout.viewport, `page overflow at ${width}px`)
          assert.ok(layout.select >= 80, `language is unreadable at ${width}px`)
          assert.ok(layout.current + 1 >= layout.currentText, `page name is clipped at ${width}px`)
          assert.ok(
            layout.currentRight <= layout.breadcrumbRight + 1,
            `page name extends outside its container at ${width}px`,
          )
        }
      }
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS responsive header preserves language and page name in both applications')
}
