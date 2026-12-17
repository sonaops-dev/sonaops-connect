import assert from 'node:assert/strict'

export async function checkCallLogsAccess(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    const log = {
      request_id: 'example-request',
      app_id: 'app',
      api_id: 'api',
      method: 'GET',
      status: 200,
      code: 'OK',
      latency_ms: 1,
      occurred_at: '2026-01-01T00:00:00Z',
      outcome: 'success',
      upstream_observation: 'success',
      termination_reason: 'completed',
      write_outcome_unknown: false,
      response_bytes: 1,
      first_event_ms: 0,
      event_count: 0,
    }
    let mode = 'ok',
      release,
      notify
    let pending = new Promise((resolve) => {
      release = resolve
    })
    let started = new Promise((resolve) => {
      notify = resolve
    })
    function reset(next) {
      mode = next
      pending = new Promise((resolve) => {
        release = resolve
      })
      started = new Promise((resolve) => {
        notify = resolve
      })
    }
    try {
      await page.route('**/manage/**', async (route) => {
        const url = new URL(route.request().url())
        if (url.pathname === '/manage/session')
          return route.fulfill({ json: { role, email: 'test@example.test' } })
        if (url.pathname.endsWith('/logs')) {
          if (mode !== 'ok') {
            const outcome = mode
            notify()
            await pending
            return route.fulfill({
              status: Number(outcome),
              json: { message: outcome === '503' ? 'Unavailable' : 'Forbidden' },
            })
          }
          return route.fulfill({ json: [log] })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#logs')
      const row = page.getByRole('row').filter({ hasText: 'example-request' })
      await row.waitFor()
      await page.getByLabel('HTTP status', { exact: true }).fill('500')
      reset('503')
      await page.getByRole('button', { name: 'Search', exact: true }).click()
      await started
      assert.equal(await row.isVisible(), true)
      await row
        .getByRole('button', { name: 'View details: request example-request', exact: true })
        .click()
      const details = page.getByRole('dialog', { name: 'Request details', exact: true })
      await details.waitFor()
      release()
      await page.getByRole('alert').getByText('The previous results are still shown.').waitFor()
      assert.equal(await details.isVisible(), true)
      await details.getByRole('button', { name: 'Close', exact: true }).click()
      assert.equal(await page.getByLabel('HTTP status', { exact: true }).inputValue(), '500')
      reset('401')
      await page.getByRole('button', { name: 'Search', exact: true }).click()
      await started
      await row
        .getByRole('button', { name: 'View details: request example-request', exact: true })
        .click()
      await details.waitFor()
      release()
      await details.waitFor({ state: 'hidden' })
      await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
      assert.equal(await row.isVisible(), false)
      assert.equal(await page.getByLabel('HTTP status', { exact: true }).inputValue(), '500')
      mode = 'ok'
      await page.getByRole('alert').getByRole('button', { name: 'Refresh', exact: true }).click()
      await row.waitFor()
      reset('403')
      await page.getByRole('button', { name: 'Search', exact: true }).click()
      await started
      release()
      await page
        .getByRole('alert')
        .getByText('You no longer have permission to view this data.')
        .waitFor()
      assert.equal(await row.isVisible(), false)
      mode = 'ok'
      await page.getByRole('alert').getByRole('button', { name: 'Refresh', exact: true }).click()
      await row.waitFor()
      assert.equal(await page.getByLabel('HTTP status', { exact: true }).inputValue(), '500')
    } finally {
      release?.()
      await page.context().close()
    }
  }
  console.log('PASS request logs preserve snapshots and hide restricted data in both applications')
}
