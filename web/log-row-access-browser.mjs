import assert from 'node:assert/strict'

export async function checkLogRowAccess(browser, consoleOrigin, portalOrigin) {
  for (const [origin, role] of [
    [consoleOrigin, 'admin'],
    [portalOrigin, 'developer'],
  ]) {
    const page = await browser.newPage({ locale: 'en-US' })
    try {
      await page.route('**/manage/**', (route) => {
        const path = new URL(route.request().url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role, email: 'user@example.test' } })
        if (path.endsWith('/logs'))
          return route.fulfill({
            json: ['request-one', 'request-two'].map((id) => ({
              request_id: id,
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
            })),
          })
        if (path.endsWith('/audit'))
          return route.fulfill({
            json: ['request-one', 'request-two', undefined, undefined].map((request_id, index) => ({
              request_id,
              credential_id: `credential-${index + 1}`,
              actor: 'admin',
              action: 'api.updated',
              subject: 'orders',
              occurred_at: '2026-01-01T00:00:00Z',
            })),
          })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#logs')
      await page
        .getByRole('button', { name: 'View details: request request-one', exact: true })
        .waitFor()
      await page
        .getByRole('button', { name: 'View details: request request-two', exact: true })
        .click()
      const dialog = page.getByRole('dialog', { name: 'Request details', exact: true })
      await dialog.getByText('request-two', { exact: true }).waitFor()
      assert.equal(await dialog.getByText('request-one', { exact: true }).count(), 0)
      if (role === 'admin') {
        await dialog.getByRole('button', { name: 'Close', exact: true }).click()
        await page.goto(origin + '/#audit')
        await page
          .getByRole('button', {
            name: /^View details: api\.updated orders .*\(request-one\), row 1$/,
          })
          .waitFor()
        await page
          .getByRole('button', {
            name: /^View details: api\.updated orders .*\(request-two\), row 2$/,
          })
          .click()
        await page
          .getByRole('dialog', { name: 'Audit event details', exact: true })
          .getByText('request-two', { exact: true })
          .waitFor()
        await page
          .getByRole('dialog', { name: 'Audit event details' })
          .getByRole('button', { name: 'Close' })
          .click()
        await page
          .getByRole('button', { name: /^View details: api\.updated orders .*\(—\), row 3$/ })
          .waitFor()
        await page
          .getByRole('button', { name: /^View details: api\.updated orders .*\(—\), row 4$/ })
          .click()
        await page
          .getByRole('dialog', { name: 'Audit event details' })
          .getByText('credential-4', { exact: true })
          .waitFor()
      }
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS request and audit row actions identify the selected record')
}
