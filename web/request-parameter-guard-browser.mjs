import assert from 'node:assert/strict'

export async function checkRequestParameterGuard(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json: route.request().url().endsWith('/session')
          ? { role: 'admin', email: 'admin@example.test' }
          : [],
      }),
    )
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page.getByLabel('Public method', { exact: true }).click()
    await page
      .locator('.arco-select-option:visible')
      .filter({ hasText: /^POST$/ })
      .last()
      .click()
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Request configuration', { exact: true })
      .click()
    const request = page.locator('#api-request-public')
    const add = request.getByRole('button', { name: 'Add query parameter', exact: true })
    await add.click()
    await request.getByRole('button', { name: 'Remove parameter', exact: true }).click()
    assert.equal(await page.getByRole('dialog', { name: 'Discard parameter settings?' }).count(), 0)
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Add query parameter',
    )
    await add.click()
    const name = request.getByLabel('Public request Query name', { exact: true })
    await name.fill('limit')
    await name.blur()
    const value = request.getByLabel('Default value (JSON)', { exact: true })
    await value.fill('{')
    const required = request.getByRole('checkbox', { name: 'Required', exact: true })
    await required.locator('..').click()
    let dialog = page.getByRole('dialog', { name: 'Discard parameter settings?', exact: true })
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await value.inputValue(), '{')
    assert.equal(await required.isChecked(), false)
    await request.getByRole('button', { name: 'Remove parameter', exact: true }).click()
    dialog = page.getByRole('dialog', { name: 'Discard parameter settings?', exact: true })
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await value.inputValue(), '{')
    await value.fill('123')
    await required.locator('..').click()
    await dialog.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(await required.isChecked(), true)
    await required.locator('..').click()
    assert.equal(await value.inputValue(), '')
    await request.getByRole('button', { name: 'Remove parameter', exact: true }).click()
    await dialog.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(
      await request.getByRole('button', { name: 'Remove parameter', exact: true }).count(),
      0,
    )
    await page.waitForFunction(
      () => document.activeElement?.textContent?.trim() === 'Add query parameter',
    )
    await request
      .getByRole('checkbox', { name: 'Define public request body', exact: true })
      .locator('..')
      .click()
    const bodyRequired = request.getByRole('checkbox', { name: 'Require body', exact: true })
    await bodyRequired.locator('..').click()
    const bodyDefault = request.getByLabel('Default value (JSON)', { exact: true })
    await bodyDefault.fill('{')
    await bodyRequired.locator('..').click()
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await bodyDefault.inputValue(), '{')
    assert.equal(await bodyRequired.isChecked(), false)
    await bodyDefault.fill('{"order":1}')
    await bodyRequired.locator('..').click()
    await dialog.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(await bodyRequired.isChecked(), true)
    console.log('PASS request parameter changes protect schema and default drafts')
  } finally {
    await page.context().close()
  }
}
