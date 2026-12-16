import assert from 'node:assert/strict'

export async function checkConsumerVersionGuard(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1360, height: 900 } })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json:
          new URL(route.request().url()).pathname === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : [],
      }),
    )
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    const toggle = page.getByRole('checkbox', { name: 'Version this API for consumers' })
    await toggle.focus()
    await page.keyboard.press('Space')
    assert.equal(await toggle.evaluate((el) => document.activeElement === el), true)
    await page.keyboard.press('Space')
    assert.equal(await toggle.evaluate((el) => document.activeElement === el), true)
    assert.equal(await page.getByRole('dialog', { name: 'Discard version details?' }).count(), 0)
    await toggle.locator('..').click()
    await page.getByLabel('Operation family key').fill('orders')
    await page.getByLabel('Consumer version label').fill('v2')
    async function selectState(label) {
      await page.getByLabel('Status', { exact: true }).click()
      await page.locator('.arco-select-option:visible').getByText(label, { exact: true }).click()
    }
    const stateInput = page.getByLabel('Status', { exact: true }).locator('input')
    await stateInput.focus()
    await page.keyboard.press('Enter')
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    assert.match(await page.getByLabel('Status', { exact: true }).innerText(), /Deprecated/)
    await page.waitForFunction(() => document.activeElement?.closest('[aria-label="Status"]'))
    assert.equal(await stateInput.evaluate((el) => document.activeElement === el), true)
    await page.getByLabel('Replacement version').fill('v3')
    await page.getByLabel('Migration guide').fill('Move to the new endpoint')
    await selectState('Retired')
    await page.getByLabel('Drain verification evidence').fill('Verified zero traffic')
    await selectState('Deprecated')
    const dialog = page.getByRole('dialog', { name: 'Discard version details?' })
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await page.waitForFunction(() => document.activeElement?.closest('[aria-label="Status"]'))
    assert.equal(await stateInput.evaluate((el) => document.activeElement === el), true)
    assert.match(await page.getByLabel('Status', { exact: true }).innerText(), /Retired/)
    assert.equal(
      await page.getByLabel('Drain verification evidence').inputValue(),
      'Verified zero traffic',
    )
    await selectState('Deprecated')
    await dialog.getByRole('button', { name: 'Discard details' }).click()
    await page.waitForFunction(() => document.activeElement?.closest('[aria-label="Status"]'))
    assert.equal(await stateInput.evaluate((el) => document.activeElement === el), true)
    assert.equal(await page.getByLabel('Drain verification evidence').count(), 0)
    assert.equal(await page.getByLabel('Migration guide').inputValue(), 'Move to the new endpoint')
    await selectState('Active')
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    assert.equal(await page.getByLabel('Replacement version').inputValue(), 'v3')
    assert.equal(await page.getByLabel('Migration guide').inputValue(), 'Move to the new endpoint')
    await toggle.focus()
    await page.keyboard.press('Space')
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await page.waitForFunction(() => document.activeElement?.getAttribute('type') === 'checkbox')
    assert.equal(await toggle.evaluate((el) => document.activeElement === el), true)
    assert.equal(await page.getByLabel('Operation family key').inputValue(), 'orders')
    assert.equal(await page.getByLabel('Migration guide').inputValue(), 'Move to the new endpoint')
    await selectState('Active')
    await dialog.getByRole('button', { name: 'Discard details' }).click()
    assert.equal(await page.getByLabel('Migration guide').count(), 0)
    assert.equal(await page.getByLabel('Operation family key').inputValue(), 'orders')
    await toggle.focus()
    await page.keyboard.press('Space')
    await dialog.getByRole('button', { name: 'Discard details' }).click()
    await page.waitForFunction(() => document.activeElement?.getAttribute('type') === 'checkbox')
    assert.equal(await toggle.evaluate((el) => document.activeElement === el), true)
    assert.equal(await page.getByLabel('Operation family key').count(), 0)
    console.log('PASS consumer version changes protect lifecycle details')
  } finally {
    await page.context().close()
  }
}
