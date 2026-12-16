import assert from 'node:assert/strict'
export async function checkFormatChanges(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1360, height: 900 } })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/session', (route) =>
      route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } }),
    )
    await page.route('**/manage/admin/**', (route) => route.fulfill({ json: [] }))
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page.setViewportSize({ width: 683, height: 384 })
    const apiName = page.getByLabel('API Name', { exact: true })
    await apiName.focus()
    const focusedField = await apiName.boundingBox()
    const actions = await page.locator('.editor-actions').boundingBox()
    // Chromium can round scroll offsets to device pixels while reporting fractional CSS bounds.
    assert.ok(focusedField && focusedField.y >= -1 && focusedField.y + focusedField.height <= 385)
    assert.ok(!actions || actions.y >= focusedField.y + focusedField.height)
    assert.equal(
      await page
        .locator('.editor-actions')
        .evaluate((element) => getComputedStyle(element).position),
      'static',
    )
    for (let index = 0; index < 6; index++) {
      await page.keyboard.press('Tab')
      const focus = await page.evaluate(() => {
        const element = document.activeElement
        const rect = element.getBoundingClientRect()
        const topmost = document.elementFromPoint(
          rect.left + rect.width / 2,
          rect.top + rect.height / 2,
        )
        return {
          top: rect.top,
          bottom: rect.bottom,
          coveredByActions:
            !!topmost?.closest('.editor-actions') && !element.closest('.editor-actions'),
        }
      })
      assert.ok(
        focus.top >= -1 && focus.bottom <= 385,
        'Keyboard focus should stay visible in a short viewport',
      )
      assert.equal(focus.coveredByActions, false, 'Editor actions should not cover keyboard focus')
    }
    await page.setViewportSize({ width: 1360, height: 900 })
    await page.getByLabel('API Name', { exact: true }).fill('Keep this API')
    const responseFormat = page.getByLabel('Response mode', { exact: true })
    await responseFormat.click()
    await page.locator('.arco-select-option:visible').filter({ hasText: 'WebSocket' }).click()
    let dialog = page.getByRole('dialog', { name: 'Change format?', exact: true })
    await dialog.getByText(/Request methods, request bodies/).waitFor()
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await page.getByLabel('API Name', { exact: true }).inputValue(), 'Keep this API')
    assert.match(await page.getByLabel('Response mode', { exact: true }).innerText(), /JSON/)
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Request configuration', { exact: true })
      .click()
    const body = page.getByLabel('Public request Body format', { exact: true })
    await body.selectOption('json')
    assert.equal(await body.inputValue(), 'json')
    const bodyToggle = page.getByRole('checkbox', {
      name: 'Define public request body',
      exact: true,
    })
    assert.equal(await bodyToggle.isChecked(), true)
    await bodyToggle.locator('..').click()
    dialog = page.getByRole('dialog', { name: 'Change format?', exact: true })
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await bodyToggle.isChecked(), true)
    assert.equal(await body.inputValue(), 'json')
    await body.selectOption('raw')
    dialog = page.getByRole('dialog', { name: 'Change format?', exact: true })
    await dialog
      .getByText('Current request body schema or raw body settings', { exact: true })
      .waitFor()
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await body.inputValue(), 'json')
    assert.equal(
      await page.getByLabel('Upstream request Body format', { exact: true }).inputValue(),
      'none',
    )
    await body.selectOption('raw')
    await page
      .getByRole('dialog', { name: 'Change format?', exact: true })
      .getByRole('button', { name: 'Change format', exact: true })
      .click()
    assert.equal(await body.inputValue(), 'raw')
    assert.equal(
      await page.getByLabel('Upstream request Body format', { exact: true }).inputValue(),
      'raw',
    )
    console.log('PASS API format confirmation, cancellation and coupled request formats')
  } finally {
    await page.context().close()
  }
}
