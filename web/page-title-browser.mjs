import assert from 'node:assert/strict'

export async function checkPageTitles(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role, target, english, chinese, workspace, workspaceZh] of [
    [consoleOrigin, 'admin', 'APIs', 'APIs', 'API', 'Admin Console', '管理控制台'],
    [
      portalOrigin,
      'developer',
      'My Applications',
      'My Applications',
      '我的应用',
      'Developer Portal',
      '开发者门户',
    ],
  ]) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let brand = 'Example platform'
    try {
      await page.route('**/platform', (route) =>
        route.fulfill({ json: { title: brand, support_email: '' } }),
      )
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role, email: 'user@example.test' } })
        if (path.endsWith('/overview'))
          return route.fulfill({
            json: { apis: 0, applications: 0, developers: 0, calls: 0, errors: 0 },
          })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#overview')
      await page.waitForFunction(
        (expected) => document.title === expected,
        `Overview · ${workspace} · ${brand}`,
      )
      await page.getByRole('link', { name: target, exact: true }).click()
      await page.waitForFunction(
        (expected) => document.title === expected,
        `${english} · ${workspace} · ${brand}`,
      )
      await page.goBack()
      await page.waitForFunction(
        (expected) => document.title === expected,
        `Overview · ${workspace} · ${brand}`,
      )
      await page.goForward()
      await page.waitForFunction(
        (expected) => document.title === expected,
        `${english} · ${workspace} · ${brand}`,
      )
      if (role === 'admin') {
        await page.getByRole('button', { name: 'New API', exact: true }).click()
        await page.getByLabel('API Name', { exact: true }).fill('Unsaved draft')
        page.once('dialog', (dialog) => dialog.dismiss())
        await page.getByRole('link', { name: 'Overview', exact: true }).click()
        assert.equal(new URL(page.url()).hash, '#apis')
        assert.equal(await page.title(), `APIs · ${workspace} · ${brand}`)
      }
      await page.locator('.language-select').selectOption('zh-CN')
      await page.waitForFunction(
        (expected) => document.title === expected,
        `${chinese} · ${workspaceZh} · ${brand}`,
      )
      assert.equal(await page.locator('html').getAttribute('lang'), 'zh-CN')
      brand = 'Updated platform'
      await page.evaluate(() => window.dispatchEvent(new Event('focus')))
      await page.waitForFunction(
        (expected) => document.title === expected,
        `${chinese} · ${workspaceZh} · ${brand}`,
      )
    } finally {
      await page.context().close()
    }
  }
  const page = await browser.newPage({ locale: 'en-US' })
  try {
    await page.route('**/platform', (route) =>
      route.fulfill({ json: { title: 'Example platform', support_email: '' } }),
    )
    await page.route('**/manage/session', (route) =>
      route.fulfill({ status: 503, json: { message: 'Unavailable' } }),
    )
    await page.goto(consoleOrigin + '/#apis')
    await page.getByText('Unavailable', { exact: true }).waitFor()
    await page.waitForFunction(() => document.title === 'Admin Console · Example platform')
  } finally {
    await page.context().close()
  }
  console.log('PASS page titles track navigation, language, platform and session state')
}
