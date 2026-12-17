import assert from 'node:assert/strict'

export async function checkSchemaPropertyGuard(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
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
    await page.goto(origin + '/#schemas')
    await page.getByRole('button', { name: 'New shared schema', exact: true }).click()
    const drawer = page.getByRole('dialog', { name: 'Shared schema', exact: true })
    await page.getByLabel('Schema definition type', { exact: true }).click()
    await page
      .locator('.arco-select-option:visible')
      .filter({ hasText: /^object$/ })
      .last()
      .click()
    const root = drawer.getByRole('group', { name: 'Schema definition', exact: true })
    await root.getByRole('button', { name: 'Add property', exact: true }).first().click()
    await root.getByRole('button', { name: 'Remove property', exact: true }).first().click()
    assert.equal(await page.getByRole('dialog', { name: 'Discard property settings?' }).count(), 0)
    await root.getByRole('button', { name: 'Add property', exact: true }).first().click()
    const name = root.getByLabel('Schema property name', { exact: true }).first()
    await name.fill('order')
    await name.blur()
    const order = drawer.getByRole('group', { name: 'order', exact: true })
    const invalid = order.getByLabel('Allowed values (JSON array)', { exact: true })
    await invalid.fill('["unfinished"')
    await root.getByRole('button', { name: 'Remove property', exact: true }).first().click()
    const confirm = page.getByRole('dialog', { name: 'Discard property settings?', exact: true })
    await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await invalid.inputValue(), '["unfinished"')
    await root.getByRole('button', { name: 'Remove property', exact: true }).first().click()
    await confirm.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(await order.count(), 0)
    console.log('PASS schema property deletion protects configured and invalid drafts')
  } finally {
    await page.context().close()
  }
  const editor = await browser.newPage({ locale: 'en-US' })
  editor.setDefaultTimeout(10000)
  try {
    await editor.route('**/manage/**', (route) =>
      route.fulfill({
        json:
          new URL(route.request().url()).pathname === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : [],
      }),
    )
    await editor.goto(origin + '/#apis')
    await editor.getByRole('button', { name: 'New API', exact: true }).click()
    await editor.getByLabel('Public method', { exact: true }).click()
    await editor
      .locator('.arco-select-option:visible')
      .filter({ hasText: /^POST$/ })
      .last()
      .click()
    await editor
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Request configuration', { exact: true })
      .click()
    const request = editor.locator('#api-request-public')
    await request
      .getByRole('checkbox', { name: 'Define public request body' })
      .locator('..')
      .click()
    await request.getByRole('button', { name: 'Add property', exact: true }).first().click()
    const property = request.locator('[data-schema-property]').first()
    await property.getByLabel('Schema property name', { exact: true }).fill('order')
    await property.getByLabel('Schema property name', { exact: true }).blur()
    const value = property.getByLabel('Default value (JSON)', { exact: true })
    await value.fill('{')
    const required = property.getByRole('checkbox', { name: 'Required', exact: true }).first()
    await required.locator('..').click()
    const confirm = editor.getByRole('dialog', { name: 'Discard property settings?', exact: true })
    await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await required.isChecked(), false)
    assert.equal(await value.inputValue(), '{')
    await value.fill('123')
    await required.locator('..').click()
    await confirm.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(await required.isChecked(), true)
    await required.locator('..').click()
    assert.equal(await value.inputValue(), '')
    console.log('PASS required properties protect valid defaults and invalid input')
  } finally {
    await editor.context().close()
  }
}
