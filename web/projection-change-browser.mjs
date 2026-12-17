import assert from 'node:assert/strict'

export async function checkProjectionChange(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(7000)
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
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Response configuration', { exact: true })
      .click()
    await page.getByRole('checkbox', { name: 'Define response data', exact: true }).check()
    const kind = page.getByLabel('Data mapping output kind', { exact: true })
    async function choose(label) {
      await kind.evaluate((element) => element.scrollIntoView({ block: 'center' }))
      await kind.click()
      await page
        .locator('.arco-select-option:visible')
        .filter({ hasText: new RegExp('^' + label + '$') })
        .last()
        .click()
    }
    await choose('Value')
    const source = page.getByLabel('Data mapping source path', { exact: true })
    await source.fill('orders.total')
    const cel = page.getByRole('checkbox', { name: 'CEL', exact: true }).first()
    await cel.click()
    const dialog = page.getByRole('dialog', {
      name: 'Discard response mapping details?',
      exact: true,
    })
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await source.inputValue(), 'orders.total')
    assert.equal(await cel.isChecked(), false)
    await cel.click()
    await dialog.getByRole('button', { name: 'Discard details', exact: true }).click()
    const expression = page.getByLabel('Expression', { exact: true }).first()
    await expression.fill('orders.total * 2')
    await choose('Object')
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await expression.inputValue(), 'orders.total * 2')
    assert.match(await kind.innerText(), /Value/)
    await page.waitForFunction(() =>
      document
        .querySelector('[aria-label="Data mapping output kind"]')
        ?.contains(document.activeElement),
    )
    await choose('Object')
    await dialog.getByRole('button', { name: 'Discard details', exact: true }).click()
    await page.waitForFunction(() =>
      document
        .querySelector('[aria-label="Data mapping output kind"]')
        ?.contains(document.activeElement),
    )
    await page.getByRole('button', { name: 'Add mapped property', exact: true }).first().click()
    await page.getByRole('button', { name: 'Remove mapping', exact: true }).first().click()
    assert.equal(await dialog.count(), 0)
    assert.equal(await page.getByRole('group', { name: 'field1', exact: true }).count(), 0)
    await page.getByRole('button', { name: 'Add mapped property', exact: true }).first().click()
    await page.getByLabel('Response mapping property', { exact: true }).first().fill('custom_name')
    await page.getByLabel('Response mapping property', { exact: true }).first().blur()
    const child = page.getByRole('group', { name: 'custom_name', exact: true })
    await page.getByRole('button', { name: 'Remove mapping', exact: true }).first().click()
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(
      await child.getByLabel('custom_name source path', { exact: true }).inputValue(),
      '',
    )
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Remove mapping',
    )
    await child.getByLabel('custom_name source path', { exact: true }).fill('upstream.id')
    await page.getByRole('button', { name: 'Remove mapping', exact: true }).first().click()
    await dialog.getByRole('button', { name: 'Discard details', exact: true }).click()
    assert.equal(await child.count(), 0)
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Add mapped property',
    )
    console.log('PASS response mapping protects configured output, expressions and nested fields')
  } finally {
    await page.context().close()
  }
}
