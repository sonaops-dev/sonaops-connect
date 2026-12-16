import assert from 'node:assert/strict'

export async function checkSharedUI(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 700 } })
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json: route.request().url().endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : route.request().url().endsWith('/developers')
            ? [
                {
                  id: '1',
                  name: 'Developer',
                  email: 'developer@example.test',
                  kind: 'individual',
                  enabled: true,
                  application_count: 0,
                  api_ids: [],
                },
              ]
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
    await page.setViewportSize({ width: 320, height: 384 })
    await page.getByRole('button', { name: 'Create developer', exact: true }).first().click()
    const dialog = page.getByRole('dialog', { name: 'Create developer', exact: true })
    await dialog.waitFor()
    const modalHeading = await page.locator('.arco-modal-header').boundingBox()
    assert.ok(
      modalHeading && modalHeading.y >= -1 && modalHeading.y + modalHeading.height <= 385,
      'Modal heading should remain visible when opened in a short viewport',
    )
    assert.equal(await dialog.evaluate((element) => element === document.activeElement), true)
    await page.keyboard.press('Tab')
    const firstField = await page.evaluate(() =>
      document.activeElement.getBoundingClientRect().toJSON(),
    )
    assert.ok(
      firstField.top >= -1 && firstField.bottom <= 385,
      'First field should be visible to keyboard users',
    )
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
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.setViewportSize({ width: 320, height: 700 })
    const search = page.getByLabel('Filter this list', { exact: true })
    await search.focus()
    await page.keyboard.press('Tab')
    assert.equal(
      await page.evaluate(() => document.activeElement.textContent.trim()),
      'Scroll left',
    )
    await page.keyboard.press('Tab')
    assert.equal(
      await page.evaluate(() => document.activeElement.textContent.trim()),
      'Scroll right',
    )
    await page.keyboard.press('Tab')
    const region = page.getByRole('region', { name: 'Scrollable table', exact: true })
    assert.equal(await region.evaluate((element) => element === document.activeElement), true)
    await page.keyboard.press('ArrowRight')
    await page.waitForFunction(() => document.querySelector('.arco-table-content')?.scrollLeft > 0)
    const clippedControls = await page
      .locator('.arco-table-td .arco-tag, .arco-table-td .arco-btn')
      .evaluateAll((elements) =>
        elements
          .filter(
            (element) =>
              element.scrollWidth > element.clientWidth + 1 ||
              element.scrollHeight > element.clientHeight + 1,
          )
          .map((element) => element.textContent.trim()),
      )
    assert.deepEqual(clippedControls, [], 'Table status and action labels should remain readable')
    const actionWordLines = await page
      .getByRole('button', { name: /^Manage developer / })
      .evaluate((button) => {
        const walker = document.createTreeWalker(button, NodeFilter.SHOW_TEXT)
        let text = walker.nextNode()
        while (text && !text.textContent.includes('developer')) text = walker.nextNode()
        const start = text.textContent.indexOf('developer')
        const range = document.createRange()
        range.setStart(text, start)
        range.setEnd(text, start + 'developer'.length)
        return range.getClientRects().length
      })
    assert.equal(actionWordLines, 1, 'Table actions should wrap between words')
    await page.setViewportSize({ width: 1366, height: 900 })
    await region.waitFor({ state: 'detached' })
    const management = page.locator('.sidebar a[href="#management-clients"]')
    const fits = await management.evaluate((link) => {
      const range = document.createRange()
      range.selectNodeContents(link)
      const parent = link.closest('.arco-menu-item').getBoundingClientRect()
      return [...range.getClientRects()].every(
        (rect) =>
          rect.left >= parent.left &&
          rect.right <= parent.right &&
          rect.top >= parent.top &&
          rect.bottom <= parent.bottom,
      )
    })
    assert.equal(fits, true, 'Long navigation labels should fit inside the menu item')
    await page.getByRole('button', { name: 'Collapse navigation', exact: true }).click()
    await page.keyboard.press('Shift+Tab')
    assert.equal(
      await page
        .locator('.sidebar')
        .evaluate((element) => Math.round(element.getBoundingClientRect().width)),
      232,
    )
    assert.equal(
      await page.evaluate(() => getComputedStyle(document.activeElement).outlineStyle),
      'solid',
    )
    assert.equal(
      await page
        .locator('.sidebar')
        .evaluate((element) => element.contains(document.activeElement)),
      true,
    )
    console.log('PASS shared mobile header, dialog keyboard order and scrollable table')
  } finally {
    await page.context().close()
  }
}
