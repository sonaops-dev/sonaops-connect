import assert from 'node:assert/strict'

export async function checkPortalCreatedOverflow(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 720 } })
  page.setDefaultTimeout(10000)
  const name = 'a'.repeat(120)
  let applications = []
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', role: 'developer', email: 'dev@example.test' } })
      if (path === '/manage/portal/applications' && request.method() === 'POST') {
        applications = [
          { id: 'app-1', name, description: '', enabled: true, api_ids: [], ip_allowlist: [] },
        ]
        return route.fulfill({ status: 201, json: applications[0] })
      }
      return route.fulfill({ json: path === '/manage/portal/applications' ? applications : [] })
    })
    await page.route('**/auth/apps/app-1/credentials', (route) => route.fulfill({ json: [] }))
    await page.goto(origin + '/#applications')
    await page.getByRole('button', { name: 'Create application', exact: true }).first().click()
    await page.getByLabel('Application name', { exact: true }).fill(name)
    await page.getByRole('button', { name: 'Save application', exact: true }).click()
    const alert = page.locator('.created-application')
    await alert.waitFor()
    await page
      .getByRole('dialog', { name: 'Create application', exact: true })
      .waitFor({ state: 'hidden' })
    for (const width of [320, 375, 800]) {
      await page.setViewportSize({ width, height: 720 })
      for (const language of ['en', 'zh-CN']) {
        await page.locator('.language-select').selectOption(language)
        const bounds = await alert.evaluate((node) => {
          const body = node.querySelector('.arco-alert-body').getBoundingClientRect()
          return [...node.querySelectorAll('p, button')].map((child) => {
            const rect = child.getBoundingClientRect()
            return {
              left: rect.left,
              right: rect.right,
              bodyLeft: body.left,
              bodyRight: body.right,
              scroll: child.scrollWidth,
              width: child.clientWidth,
            }
          })
        })
        for (const rect of bounds) {
          assert.ok(
            rect.left >= rect.bodyLeft - 1 && rect.right <= rect.bodyRight + 1,
            `${width}px ${language}: alert content exceeds its body`,
          )
          assert.ok(
            rect.scroll <= rect.width + 1,
            `${width}px ${language}: alert content is clipped`,
          )
        }
      }
    }
    await page.locator('.language-select').selectOption('en')
    await page
      .getByRole('button', { name: 'Generate application credentials', exact: true })
      .click()
    await page.getByRole('dialog', { name: 'Application credentials', exact: true }).waitFor()
    console.log('PASS created application notice wraps long names and keeps next actions available')
  } finally {
    await page.context().close()
  }
}
