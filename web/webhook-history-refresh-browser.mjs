import assert from 'node:assert/strict'

export async function checkWebhookHistoryRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let deliveryStatus = 200
  let attemptsStatus = 200
  let releaseDelivery, deliveryStarted, releaseAttempt, attemptStarted
  let replayCount = 0
  const target = {
    id: 'target-id',
    key: 'example',
    url: 'https://example.test/hook',
    enabled: true,
    rotated_at: '',
  }
  const delivery = {
    id: 'delivery-id',
    event_id: 'example-event',
    state: 'failed',
    attempts: 1,
    replays: 0,
    next_attempt_at: '',
  }
  try {
    await page.route('**/manage/**', async (route) => {
      const req = route.request(),
        path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path.endsWith('/targets')) return route.fulfill({ json: [target] })
      if (path.endsWith('/deliveries') && deliveryStatus === 999) {
        await new Promise((resolve) => {
          releaseDelivery = resolve
          deliveryStarted()
        })
        return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
      }
      if (path.endsWith('/deliveries'))
        return deliveryStatus === 200
          ? route.fulfill({ json: [delivery] })
          : route.fulfill({ status: deliveryStatus, json: { message: 'Unavailable' } })
      if (path.endsWith('/attempts') && attemptsStatus === 999) {
        await new Promise((resolve) => {
          releaseAttempt = resolve
          attemptStarted()
        })
        return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
      }
      if (path.endsWith('/attempts'))
        return attemptsStatus === 200
          ? route.fulfill({
              json: [
                {
                  number: 1,
                  started_at: '2025-01-01T00:00:00Z',
                  outcome: 'failed',
                  reason: 'test-reason',
                },
              ],
            })
          : route.fulfill({ status: attemptsStatus, json: { message: 'Unavailable' } })
      if (path.endsWith('/replay')) {
        replayCount++
        return route.fulfill({ json: {} })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#webhook-delivery')
    await page.getByText('example-event', { exact: true }).waitFor()
    deliveryStatus = 503
    await page.getByRole('button', { name: 'Refresh', exact: true }).last().click()
    await page
      .getByText(/may be out of date|out of date/i)
      .first()
      .waitFor()
    await page.getByText('example-event', { exact: true }).waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Replay delivery', exact: true }).isDisabled(),
      true,
    )
    deliveryStatus = 403
    await page.getByRole('button', { name: 'Refresh', exact: true }).last().click()
    await page.getByText('example-event', { exact: true }).waitFor({ state: 'hidden' })
    const heldDelivery = new Promise((resolve) => {
      deliveryStarted = resolve
    })
    deliveryStatus = 999
    await page.getByRole('button', { name: 'Refresh', exact: true }).last().click()
    await heldDelivery
    assert.equal(await page.getByText('example-event', { exact: true }).isVisible(), false)
    releaseDelivery()
    await page
      .getByRole('button', { name: 'Refresh', exact: true })
      .last()
      .waitFor({ state: 'visible' })
    await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('button')).some(
        (button) => button.textContent?.trim() === 'Refresh' && !button.disabled,
      ),
    )
    assert.equal(await page.getByText('example-event', { exact: true }).isVisible(), false)
    deliveryStatus = 200
    await page.getByRole('button', { name: 'Refresh', exact: true }).last().click()
    await page.getByText('example-event', { exact: true }).waitFor()
    await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('button')).some(
        (button) => button.textContent?.trim() === 'Replay delivery' && !button.disabled,
      ),
    )
    await page.getByRole('button', { name: 'Attempts', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Attempts', exact: true })
    await dialog.getByText('test-reason', { exact: true }).waitFor()
    attemptsStatus = 401
    await page
      .getByRole('button', { name: 'Attempts', exact: true })
      .evaluate((button) => button.click())
    await dialog.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
    assert.equal(await dialog.getByText('test-reason').isVisible(), false)
    const heldAttempt = new Promise((resolve) => {
      attemptStarted = resolve
    })
    attemptsStatus = 999
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await heldAttempt
    assert.equal(await dialog.getByText('test-reason').isVisible(), false)
    releaseAttempt()
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).waitFor()
    assert.equal(await dialog.getByText('test-reason').isVisible(), false)
    attemptsStatus = 200
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await dialog.getByText('test-reason', { exact: true }).waitFor()
    assert.equal(replayCount, 0)
    console.log('PASS webhook history refresh, permissions and replay guard')
  } finally {
    releaseDelivery?.()
    releaseAttempt?.()
    await page.context().close()
  }
}
