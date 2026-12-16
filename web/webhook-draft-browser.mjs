import assert from 'node:assert/strict'

export async function checkWebhookDraft(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1280, height: 800 } })
  const targets = ['alpha', 'beta'].map((key) => ({
    id: key,
    key,
    url: `https://${key}.example.test`,
    enabled: true,
    rotated_at: '',
  }))
  let releaseSend
  let targetCreates = 0
  let markStarted
  const sendStarted = new Promise((resolve) => {
    markStarted = resolve
  })
  await page.route('**/manage/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === '/manage/session')
      return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
    if (path === '/manage/admin/webhook-delivery/targets') {
      if (request.method() === 'POST') targetCreates++
      return route.fulfill({ json: targets })
    }
    if (path === '/manage/admin/webhook-delivery/events' && request.method() === 'POST') {
      await new Promise((resolve) => {
        releaseSend = resolve
        markStarted()
      })
      return route.fulfill({ json: { id: 'event-1', replayed: false } })
    }
    return route.fulfill({ json: [] })
  })
  try {
    await page.goto(origin + '/#webhook-delivery')
    await page.getByRole('button', { name: 'Add destination', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Add destination', exact: true })
    await dialog.getByLabel('Destination key', { exact: true }).fill('new-destination')
    page.once('dialog', (prompt) => prompt.dismiss())
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(
      await dialog.getByLabel('Destination key', { exact: true }).inputValue(),
      'new-destination',
    )
    assert.equal(
      await page.evaluate(() =>
        window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
      ),
      false,
    )
    page.once('dialog', (prompt) => prompt.accept())
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await page.getByRole('button', { name: 'Add destination', exact: true }).click()
    assert.equal(await dialog.getByLabel('Destination key', { exact: true }).inputValue(), '')
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    const eventID = page.getByLabel('Event ID', { exact: true })
    const payload = page.getByLabel('Event JSON', { exact: true })
    await eventID.fill('draft-event')
    await payload.fill('{"test": true}')
    await page.getByRole('button', { name: 'Add destination', exact: true }).click()
    await dialog.getByLabel('Destination key', { exact: true }).fill('new-destination')
    await dialog
      .getByLabel('Destination HTTPS URL', { exact: true })
      .fill('https://new.example.test')
    page.once('dialog', (prompt) => prompt.dismiss())
    await dialog.getByRole('button', { name: 'Add destination', exact: true }).click()
    assert.equal(targetCreates, 0)
    assert.equal(
      await dialog.getByLabel('Destination key', { exact: true }).inputValue(),
      'new-destination',
    )
    page.once('dialog', (prompt) => prompt.accept())
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await eventID.inputValue(), 'draft-event')
    const destination = page.getByLabel('Destination', { exact: true })
    page.once('dialog', (prompt) => prompt.dismiss())
    await destination.selectOption('beta')
    assert.equal(await destination.inputValue(), 'alpha')
    assert.equal(await eventID.inputValue(), 'draft-event')
    page.once('dialog', (prompt) => prompt.dismiss())
    await page.getByRole('button', { name: 'Refresh', exact: true }).first().click()
    assert.equal(await payload.inputValue(), '{"test": true}')
    page.once('dialog', (prompt) => prompt.dismiss())
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    assert.equal(new URL(page.url()).hash, '#webhook-delivery')
    page.once('dialog', (prompt) => prompt.accept())
    await destination.selectOption('beta')
    assert.equal(await eventID.inputValue(), '')
    await eventID.fill('event-1')
    await payload.fill('{"test": true}')
    await page.getByRole('button', { name: 'Queue event', exact: true }).click()
    await sendStarted
    assert.equal(await eventID.isDisabled(), true)
    assert.equal(await payload.isDisabled(), true)
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    assert.equal(new URL(page.url()).hash, '#webhook-delivery')
    releaseSend()
    await page.getByRole('status').filter({ hasText: 'Event queued.' }).waitFor()
    assert.equal(
      await page.evaluate(() =>
        window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
      ),
      true,
    )
    await page.getByRole('link', { name: 'Overview', exact: true }).click()
    await page.getByRole('heading', { name: 'Overview', exact: true }).waitFor()
    console.log('PASS webhook destination and event draft protection')
  } finally {
    releaseSend?.()
    await page.context().close()
  }
}
