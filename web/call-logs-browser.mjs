import assert from 'node:assert/strict'

export async function checkCallLogs(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1360, height: 900 } })
    let failFilteredRequest = true
    const log = {
      request_id: 'request-example',
      app_id: 'app-example',
      api_id: 'api-example',
      method: 'GET',
      status: 200,
      code: 'OK',
      latency_ms: 10,
      occurred_at: '2026-01-01T00:00:00Z',
      outcome: 'success',
      upstream_observation: 'success',
      termination_reason: 'completed',
      write_outcome_unknown: false,
      response_bytes: 12,
      first_event_ms: 0,
      event_count: 0,
    }
    try {
      await page.route('**/manage/**', async (route) => {
        const url = new URL(route.request().url())
        if (url.pathname === '/manage/session') {
          await route.fulfill({ json: { role, email: 'test@example.invalid' } })
        } else if (url.pathname.endsWith('/logs')) {
          if (url.searchParams.get('status') === '500' && failFilteredRequest) {
            failFilteredRequest = false
            await route.fulfill({ status: 503, json: { message: 'Logs unavailable' } })
          } else {
            await route.fulfill({ json: url.searchParams.has('status') ? [] : [log] })
          }
        } else {
          await route.fulfill({ json: [] })
        }
      })
      await page.goto(origin + '/#logs')
      await page.getByText('request-example', { exact: true }).waitFor()
      await page.getByLabel('HTTP status', { exact: true }).fill('500')
      await page.getByRole('button', { name: 'Search', exact: true }).click()
      await page.getByRole('alert').getByText('The previous results are still shown.').waitFor()
      await page.getByText('request-example', { exact: true }).waitFor()
      await page.getByText('No filters applied.', { exact: true }).waitFor()
      assert.equal(await page.getByLabel('HTTP status', { exact: true }).inputValue(), '500')
      await page.getByRole('alert').getByRole('button', { name: 'Refresh', exact: true }).click()
      await page.getByText('No matching request logs', { exact: true }).waitFor()
      await page.locator('.results-note').getByText('HTTP status: 500').waitFor()
      await page.getByRole('button', { name: 'Clear filters', exact: true }).first().click()
      await page.getByText('request-example', { exact: true }).waitFor()
      await page.getByText('No filters applied.', { exact: true }).waitFor()
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS request log filter and retry states for console and portal')
}
