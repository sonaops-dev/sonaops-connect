import assert from 'node:assert/strict'

export async function checkVersionsRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(12000)
  const api = {
    id: 'api-1',
    name: 'Orders',
    method: 'GET',
    path: '/orders',
    group_id: '',
    upstream_id: '',
    public_response: { format: 'json' },
  }
  const plan = {
    id: 'plan-1',
    revision: 'revision',
    active_version: 1,
    added: [],
    changed: [],
    removed: [],
    effective_governance: {},
    candidates: [{ api_id: api.id, name: api.name, definition: api }],
  }
  function versions(active) {
    return [1, 2].map((id) => ({
      id,
      active: id === active,
      actor: 'admin',
      note: '',
      route_count: 1,
      upstream_count: 1,
      created_at: '2025-01-01T00:00:00Z',
      deployment: { status: id === active ? 'deploying' : 'effective', instances: [] },
    }))
  }
  let reads = 0,
    publishes = 0,
    tests = 0
  let releasePoll, notifyPoll
  const pendingPoll = new Promise((resolve) => {
    releasePoll = resolve
  })
  const pollStarted = new Promise((resolve) => {
    notifyPoll = resolve
  })
  try {
    await page.route('**/manage/**', async (route) => {
      const request = route.request(),
        path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/versions') {
        reads++
        if (reads === 2) {
          notifyPoll()
          await pendingPoll
          return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        }
        if (reads === 3) return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
        return route.fulfill({ json: versions(reads >= 5 ? 2 : 1) })
      }
      if (path === '/manage/admin/apis') return route.fulfill({ json: [api] })
      if (path === '/manage/admin/publish/plan') return route.fulfill({ json: plan })
      if (path === '/manage/admin/change-sets/plan-1/test') {
        tests++
        return route.fulfill({ json: { passed: true } })
      }
      if (path === '/manage/admin/change-sets/plan-1/review')
        return route.fulfill({ json: { revision: 'reviewed' } })
      if (path === '/manage/admin/change-sets/plan-1/mock')
        return route.fulfill({
          json: {
            url: 'https://example.test/mock',
            token: 'test-token',
            method: 'GET',
            expires_at: '2030-01-01T00:00:00Z',
          },
        })
      if (path === '/manage/admin/change-sets/plan-1/publish') {
        publishes++
        return route.fulfill({ json: {} })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#versions')
    await page.getByRole('button', { name: 'Publish release', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Publish a release', exact: true })
    await dialog
      .getByRole('checkbox', { name: /^Orders / })
      .locator('..')
      .click()
    await dialog.getByRole('button', { name: 'Preview changes', exact: true }).click()
    const sample = dialog.getByLabel('Asserted test case for Orders', { exact: true })
    await sample.fill('{"input":{},"expected_upstream":{}}')
    await dialog.getByLabel('Notes', { exact: true }).fill('Review note')
    await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).click()
    await dialog.getByRole('button', { name: 'Review tested changes', exact: true }).click()
    await dialog.getByRole('button', { name: 'Issue mock credential', exact: true }).click()
    await dialog.getByLabel('Mock credential', { exact: true }).waitFor()
    await page.waitForTimeout(3300)
    assert.equal(reads, 1)
    await dialog.getByRole('button', { name: 'Refresh', exact: true }).click()
    await pollStarted
    assert.equal(await sample.inputValue(), '{"input":{},"expected_upstream":{}}')
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    releasePoll()
    await dialog.getByText(/last successful load/i).waitFor()
    assert.equal(await dialog.getByLabel('Notes', { exact: true }).inputValue(), 'Review note')
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await page
      .getByRole('alert')
      .filter({ hasText: /permission/i })
      .waitFor()
    await dialog.waitFor({ state: 'hidden' })
    const rescue = page.getByRole('dialog', { name: 'Mock credential', exact: true })
    const rescueToken = rescue.getByLabel('Mock credential', { exact: true })
    await rescue.getByRole('button', { name: 'Show Mock credential', exact: true }).click()
    assert.equal(await rescueToken.inputValue(), 'test-token')
    assert.equal(await rescueToken.getAttribute('type'), 'text')
    await rescueToken.focus()
    await page.keyboard.press('ControlOrMeta+A')
    assert.equal(
      await rescueToken.evaluate(
        (input) => input.selectionStart === 0 && input.selectionEnd === input.value.length,
      ),
      true,
    )
    await page.evaluate(() => document.querySelector('button[aria-label="Refresh"]').click())
    await dialog.waitFor()
    assert.equal(await sample.inputValue(), '{"input":{},"expected_upstream":{}}')
    assert.equal(await dialog.getByLabel('Notes', { exact: true }).inputValue(), 'Review note')
    assert.equal(
      await dialog.getByLabel('Mock credential', { exact: true }).inputValue(),
      'test-token',
    )
    await dialog.getByRole('button', { name: 'Show Mock credential', exact: true }).click()
    const mock = dialog.getByLabel('Mock credential', { exact: true })
    assert.equal(await mock.getAttribute('type'), 'text')
    await mock.focus()
    await page.keyboard.press('ControlOrMeta+A')
    assert.equal(
      await mock.evaluate(
        (input) => input.selectionStart === 0 && input.selectionEnd === input.value.length,
      ),
      true,
    )
    await dialog.getByRole('button', { name: 'Refresh', exact: true }).click()
    await dialog
      .getByText(
        'The active release changed. Close this review and create a new preview before publishing.',
      )
      .waitFor()
    assert.equal(
      await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    assert.equal(
      await dialog.getByRole('button', { name: 'Publish release', exact: true }).isDisabled(),
      true,
    )
    assert.equal(tests, 1)
    assert.equal(publishes, 0)
    const nextPoll = page.waitForResponse(
      (response) => new URL(response.url()).pathname === '/manage/admin/versions',
    )
    page.once('dialog', (prompt) => prompt.accept())
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    await dialog.waitFor({ state: 'hidden' })
    await nextPoll
    console.log('PASS release review survives refresh failure and blocks stale publishing')
  } finally {
    releasePoll?.()
    await page.context().close()
  }
}
