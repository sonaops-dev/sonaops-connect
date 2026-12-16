import assert from 'node:assert/strict'

export async function checkWebhookToggle(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let saved
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/admin/apis' && request.method() === 'POST') {
        saved = request.postDataJSON()
        return route.fulfill({ status: 201, json: { ...saved, id: 'api-1' } })
      }
      if (path === '/manage/admin/groups')
        return route.fulfill({ json: [{ id: 'group', name: 'Orders', key: 'orders' }] })
      if (path === '/manage/admin/upstreams')
        return route.fulfill({ json: [{ id: 'upstream', name: 'Service', enabled: true }] })
      if (path === '/manage/admin/upstreams/upstream/webhook-profiles')
        return route.fulfill({ json: [{ key: 'signing', name: 'Signing', enabled: true }] })
      return route.fulfill({
        json: path === '/manage/session' ? { role: 'admin', email: 'admin@example.test' } : [],
      })
    })
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).first().click()
    const toggle = page.getByRole('checkbox', { name: 'Receive signed webhooks', exact: true })
    await toggle.click()
    assert.equal(await toggle.isChecked(), true)
    assert.equal(await page.getByRole('dialog', { name: 'Enable signed webhooks?' }).count(), 0)
    await toggle.click()
    assert.equal(await toggle.isChecked(), false)
    assert.equal(await page.getByRole('dialog', { name: 'Disable signed webhooks?' }).count(), 0)
    const path = page.getByLabel('Public path', { exact: true })
    await path.fill('/api/orders')
    await toggle.click()
    const enable = page.getByRole('dialog', { name: 'Enable signed webhooks?', exact: true })
    await enable.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await toggle.isChecked(), false)
    assert.equal(await path.inputValue(), '/api/orders')
    await toggle.click()
    await enable.getByRole('button', { name: 'Enable signed webhooks', exact: true }).click()
    assert.equal(await toggle.isChecked(), true)
    assert.equal(await path.inputValue(), '/api/webhooks/')
    const tolerance = page.getByLabel('Timestamp tolerance (seconds)', { exact: true })
    await tolerance.fill('120')
    await toggle.click()
    const disable = page.getByRole('dialog', { name: 'Disable signed webhooks?', exact: true })
    await disable.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await toggle.isChecked(), true)
    assert.equal(await tolerance.inputValue(), '120')
    await toggle.click()
    await disable.getByRole('button', { name: 'Disable signed webhooks', exact: true }).click()
    assert.equal(await toggle.isChecked(), false)
    assert.equal(await tolerance.count(), 0)
    await page.getByLabel('API Name', { exact: true }).fill('Orders webhook')
    for (const [field, option] of [
      ['API group', 'Orders'],
      ['Upstream', 'Service'],
    ]) {
      await page.getByLabel(field, { exact: true }).first().click()
      await page.locator('.arco-select-option:visible').filter({ hasText: option }).last().click()
    }
    await page.getByLabel('Upstream path', { exact: true }).fill('/events')
    await toggle.click()
    await enable.getByRole('button', { name: 'Enable signed webhooks', exact: true }).click()
    await page.getByLabel('Inbound webhook profile', { exact: true }).first().click()
    await page.locator('.arco-select-option:visible').filter({ hasText: 'Signing' }).last().click()
    await tolerance.fill('120')
    await page.getByRole('button', { name: 'Save draft', exact: true }).first().click()
    await page.waitForFunction(() => !document.querySelector('[aria-label="API Name"]'))
    assert.equal(saved.inbound_webhook.profile_key, 'signing')
    assert.equal(saved.inbound_webhook.tolerance_seconds, 120)
    assert.equal(saved.path, '/api/webhooks/')
    console.log('PASS signed webhook changes confirm before replacing route settings')
  } finally {
    await page.context().close()
  }
}
