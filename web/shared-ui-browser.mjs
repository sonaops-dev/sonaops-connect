import assert from 'node:assert/strict'

export async function checkSharedUI(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 700 } })
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json: route.request().url().endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : [],
      }),
    )
    await page.goto(origin + '/#developers')
    await page.getByRole('heading', { name: 'Developers', exact: true }).waitFor()
    const layout = await page.evaluate(() => {
      const language = document.querySelector('.language-select')
      const current = document.querySelector('.arco-breadcrumb-item:last-of-type')
      return {
        width: document.documentElement.scrollWidth,
        viewport: innerWidth,
        languageWidth: language.getBoundingClientRect().width,
        currentWidth: current.getBoundingClientRect().width,
        currentTextWidth: current.scrollWidth,
      }
    })
    assert.equal(layout.width, layout.viewport, 'Mobile layout should not overflow horizontally')
    assert.ok(layout.languageWidth >= 80, 'Selected language should remain readable on mobile')
    assert.ok(
      layout.currentWidth >= layout.currentTextWidth,
      'Current page should remain readable on mobile',
    )
    await page.getByRole('button', { name: 'Create developer', exact: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Create developer', exact: true })
    await dialog.waitFor()
    await dialog.evaluate((element) => {
      const editable = document.createElement('div')
      editable.contentEditable = 'true'
      editable.textContent = 'Editable content'
      element.append(editable)
      const button = document.createElement('button')
      button.type = 'button'
      button.tabIndex = -1
      button.textContent = 'Excluded from keyboard order'
      element.append(button)
    })
    await dialog.focus()
    await page.keyboard.press('Tab')
    await page.keyboard.press('Shift+Tab')
    assert.equal(await page.evaluate(() => document.activeElement.textContent), 'Editable content')
    assert.notEqual(
      await page.evaluate(() => document.activeElement.textContent),
      'Excluded from keyboard order',
    )
    assert.equal(await dialog.evaluate((element) => element.contains(document.activeElement)), true)
    console.log('PASS shared mobile header and dialog keyboard order')
  } finally {
    await page.context().close()
  }
}
