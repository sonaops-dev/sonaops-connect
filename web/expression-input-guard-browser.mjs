import assert from 'node:assert/strict'

export async function checkExpressionInputGuard(browser, origin) {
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
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).first().click()
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Response configuration', { exact: true })
      .click()
    await page.getByRole('checkbox', { name: 'Define response data', exact: true }).check()
    await page.getByLabel('Data mapping output kind', { exact: true }).click()
    await page
      .locator('.arco-select-option:visible')
      .filter({ hasText: /^Value$/ })
      .last()
      .click()
    await page.getByRole('checkbox', { name: 'CEL', exact: true }).first().check()
    const add = page.getByRole('button', { name: 'Add input', exact: true })
    await add.click()
    await page.getByRole('button', { name: 'Remove input value1', exact: true }).click()
    assert.equal(await page.getByRole('dialog', { name: 'Remove expression input?' }).count(), 0)
    await add.click()
    const field = page.getByLabel('Source field', { exact: true })
    await field.fill('body.amount')
    const defaults = page.getByLabel('Allowed values (JSON array)', { exact: true })
    await defaults.last().fill('{')
    await page.getByRole('button', { name: 'Remove input value1', exact: true }).click()
    const modal = page.getByRole('dialog', { name: 'Remove expression input?', exact: true })
    await modal.getByText(/value1/).waitFor()
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await field.inputValue(), 'body.amount')
    assert.equal(await defaults.last().inputValue(), '{')
    const alias = page.getByLabel('Variable', { exact: true })
    await alias.fill('bad alias')
    await alias.blur()
    assert.equal(await alias.inputValue(), 'bad alias')
    assert.equal(await alias.getAttribute('aria-invalid'), 'true')
    await page.getByRole('button', { name: 'Remove input value1', exact: true }).click()
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await alias.inputValue(), 'bad alias')
    await alias.fill('amount')
    await alias.blur()
    assert.equal(await defaults.last().inputValue(), '{')
    await add.click()
    const secondAlias = page.getByLabel('Variable', { exact: true }).last()
    await secondAlias.fill('amount')
    await secondAlias.blur()
    assert.equal(await secondAlias.getAttribute('aria-invalid'), 'true')
    assert.equal(await secondAlias.evaluate((input) => input.checkValidity()), false)
    await page.getByRole('button', { name: 'Remove input value1', exact: true }).click()
    await modal.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await secondAlias.inputValue(), 'amount')
    await secondAlias.fill('quantity')
    await secondAlias.blur()
    assert.equal(await secondAlias.evaluate((input) => input.checkValidity()), true)
    await page.getByRole('button', { name: 'Remove input quantity', exact: true }).click()
    await modal.getByRole('button', { name: 'Remove input', exact: true }).click()
    assert.equal(await defaults.last().inputValue(), '{')
    await page.getByRole('button', { name: 'Remove input amount', exact: true }).click()
    await modal.getByRole('button', { name: 'Remove input', exact: true }).click()
    await page.waitForFunction(() => document.activeElement?.textContent?.trim() === 'Add input')
    assert.equal(await field.count(), 0)
    console.log('PASS expression inputs preserve configured and invalid drafts before removal')
  } finally {
    await page.context().close()
  }
  await checkEnterSubmission(browser, origin)
}

async function checkEnterSubmission(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let saved
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/groups')
        return route.fulfill({ json: [{ id: 'group', name: 'Orders', key: 'orders' }] })
      if (path === '/manage/admin/upstreams')
        return route.fulfill({ json: [{ id: 'upstream', name: 'Service', enabled: true }] })
      if (path === '/manage/admin/apis' && request.method() === 'POST') {
        saved = request.postDataJSON()
        return route.fulfill({ status: 201, json: { ...saved, id: 'api-1' } })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).first().click()
    await page.getByLabel('API Name', { exact: true }).fill('Example')
    for (const [label, option] of [
      ['API group', 'Orders'],
      ['Upstream', 'Service'],
    ]) {
      await page.getByLabel(label, { exact: true }).first().click()
      await page.locator('.arco-select-option:visible').filter({ hasText: option }).last().click()
    }
    await page.getByLabel('Public path', { exact: true }).fill('/api/example')
    await page.getByLabel('Upstream path', { exact: true }).fill('/example')
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Response configuration', { exact: true })
      .click()
    await page.getByRole('checkbox', { name: 'Define response data', exact: true }).check()
    await page.getByLabel('Data mapping output kind', { exact: true }).click()
    await page
      .locator('.arco-select-option:visible')
      .filter({ hasText: /^Value$/ })
      .last()
      .click()
    await page.getByRole('checkbox', { name: 'CEL', exact: true }).first().check()
    await page.getByLabel('Expression', { exact: true }).first().fill('amount')
    await page.getByRole('button', { name: 'Add input', exact: true }).click()
    await page.getByLabel('Source field', { exact: true }).fill('body.amount')
    const alias = page.getByLabel('Variable', { exact: true })
    await alias.fill('bad alias')
    await alias.press('Enter')
    assert.equal(saved, undefined)
    assert.equal(await alias.inputValue(), 'bad alias')
    await alias.fill('amount')
    await alias.press('Enter')
    await page.waitForFunction(() => !document.querySelector('[aria-label="API Name"]'))
    assert.ok(saved.public_response.mapping.expression.inputs.amount)
    assert.equal(saved.public_response.mapping.expression.inputs.value1, undefined)
    assert.equal(saved.public_response.mapping.expression.inputs.amount.ref, 'body.amount')
    console.log('PASS Enter submits the current expression alias and rejects invalid drafts')
  } finally {
    await page.context().close()
  }
}
