import assert from 'node:assert/strict'

export async function checkBundlesRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', acceptDownloads: true })
  page.setDefaultTimeout(10000)
  const plan = {
    id: 'plan-1',
    name: 'Example',
    revision: 'rev-1',
    status: 'planned',
    base_version_id: 1,
    expires_at: '2030-01-01T00:00:00Z',
    changes: [],
    candidates: [
      { api_id: 'api1', name: 'Example API', definition: { public_response: { format: 'json' } } },
    ],
  }
  let planned = false,
    changeReads = 0,
    active = 1,
    releases = [1, 2],
    published = 0,
    tested = 0,
    exports = 0
  try {
    await page.route('**/manage/**', (route) => {
      const req = route.request(),
        path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'admin', role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/change-sets') {
        changeReads++
        if (changeReads === 2)
          return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        if (changeReads === 3) return route.fulfill({ status: 403, json: { message: 'Forbidden' } })
        return route.fulfill({ json: planned ? [plan] : [] })
      }
      if (path === '/manage/admin/versions')
        return route.fulfill({ json: releases.map((id) => ({ id, active: id === active })) })
      if (path === '/manage/admin/upstreams') return route.fulfill({ json: [] })
      if (path === '/manage/admin/versions/1/apis')
        return route.fulfill({
          json: [{ key: 'example', name: 'Example API', method: 'GET', path: '/example' }],
        })
      if (path === '/manage/admin/bundles/plan') {
        planned = true
        return route.fulfill({ json: plan })
      }
      if (path === '/manage/admin/change-sets/plan-1/test') {
        tested++
        return route.fulfill({ json: { passed: true } })
      }
      if (path === '/manage/admin/change-sets/plan-1/publish') {
        published++
        return route.fulfill({ json: {} })
      }
      if (path === '/manage/admin/bundles/export') {
        exports++
        return route.fulfill({ json: {} })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#bundles')
    await page.locator('input[type=file]').setInputFiles({
      name: 'example.json',
      mimeType: 'application/json',
      buffer: Buffer.from('{"name":"Example","apis":[]}'),
    })
    await page.getByRole('button', { name: 'Preview import', exact: true }).click()
    const review = page.getByRole('dialog', { name: 'Review Example', exact: true })
    await review.getByText(/last successful load/i).waitFor()
    const sample = review.getByLabel('Asserted test case for Example API', { exact: true })
    await sample.fill('{"input":{}}')
    await review.getByLabel('Release note', { exact: true }).fill('Retain this note')
    assert.equal(
      await review.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    await review.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await page
      .getByRole('alert')
      .filter({ hasText: /permission/i })
      .waitFor()
    await review.waitFor({ state: 'hidden' })
    active = 2
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await review.waitFor()
    assert.equal(
      await page.locator('input[type=file]').evaluate((input) => input.files[0]?.name),
      'example.json',
    )
    assert.equal(await sample.inputValue(), '{"input":{}}')
    assert.equal(
      await review.getByLabel('Release note', { exact: true }).inputValue(),
      'Retain this note',
    )
    await review
      .getByText(
        'The target release, import plan, or upstream mapping changed. Close this review and preview again.',
      )
      .waitFor()
    assert.equal(
      await review.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    assert.equal(tested, 0)
    assert.equal(published, 0)
    page.once('dialog', (dialog) => dialog.accept())
    await review.getByRole('button', { name: 'Close', exact: true }).click()
    active = 1
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByRole('button', { name: 'Export APIs', exact: true }).click()
    const exp = page.getByRole('dialog', { name: 'Export published APIs', exact: true })
    await exp.getByLabel('Bundle name', { exact: true }).fill('example')
    await exp
      .getByRole('checkbox', { name: /Example API/ })
      .locator('..')
      .click()
    releases = [2]
    await page.evaluate(() => document.querySelector('button[aria-label="Refresh"]').click())
    await exp
      .getByText(
        'The target release, import plan, or upstream mapping changed. Close this review and preview again.',
      )
      .waitFor()
    assert.equal(await exp.getByLabel('Bundle name', { exact: true }).inputValue(), 'example')
    assert.equal(
      await exp.getByRole('button', { name: 'Download bundle', exact: true }).isDisabled(),
      true,
    )
    assert.equal(exports, 0)
    console.log('PASS bundle review and export retain drafts and block stale targets')
  } finally {
    await page.context().close()
  }
  await checkTargetUpstreamChanges(browser, origin)
  await checkMockRecovery(browser, origin)
  await checkPlanningRace(browser, origin)
}

async function checkPlanningRace(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const plan = {
    id: 'plan-race',
    name: 'Race',
    revision: 'revision',
    status: 'planned',
    base_version_id: 1,
    expires_at: '2030-01-01T00:00:00Z',
    changes: [
      {
        key: 'orders',
        action: 'create',
        method: 'GET',
        path: '/orders',
        source_upstream: 'target',
        target_upstream: 'target',
      },
    ],
    candidates: [
      { api_id: 'api1', name: 'Orders', definition: { public_response: { format: 'json' } } },
    ],
  }
  const upstream = {
    id: 'target-id',
    identifier: 'target',
    name: 'Target',
    enabled: true,
    published: true,
    published_config: { revision: 'old', host: 'target.test' },
  }
  let planned = false,
    releasePlan,
    notifyPlan
  const pending = new Promise((resolve) => {
    releasePlan = resolve
  })
  const started = new Promise((resolve) => {
    notifyPlan = resolve
  })
  try {
    await page.route('**/manage/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/change-sets')
        return route.fulfill({ json: planned ? [plan] : [] })
      if (path === '/manage/admin/versions')
        return route.fulfill({ json: [{ id: 1, active: true }] })
      if (path === '/manage/admin/upstreams') return route.fulfill({ json: [upstream] })
      if (path === '/manage/admin/bundles/plan') {
        planned = true
        notifyPlan()
        await pending
        return route.fulfill({ json: plan })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#bundles')
    await page.locator('input[type=file]').setInputFiles({
      name: 'race.json',
      mimeType: 'application/json',
      buffer: Buffer.from('{"name":"Race","apis":[]}'),
    })
    await page.getByRole('button', { name: 'Preview import', exact: true }).click()
    await started
    upstream.published_config.revision = 'new'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    releasePlan()
    const review = page.getByRole('dialog', { name: 'Review Race', exact: true })
    await review
      .getByText(
        'The target release, import plan, or upstream mapping changed. Close this review and preview again.',
      )
      .waitFor()
    assert.equal(
      await review.getByRole('button', { name: 'Review tested changes', exact: true }).isDisabled(),
      true,
    )
    console.log('PASS bundle preview retains its pre-request upstream baseline')
  } finally {
    releasePlan?.()
    await page.context().close()
  }
}

async function checkMockRecovery(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const plan = {
    id: 'plan-mock',
    name: 'Mock example',
    revision: 'revision',
    status: 'planned',
    base_version_id: 1,
    expires_at: '2030-01-01T00:00:00Z',
    changes: [],
    candidates: [
      { api_id: 'api1', name: 'Orders', definition: { public_response: { format: 'json' } } },
    ],
  }
  let reads = 0
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/change-sets') {
        reads++
        return reads === 2
          ? route.fulfill({ status: 401, json: { message: 'Unauthorized' } })
          : route.fulfill({ json: [plan] })
      }
      if (path === '/manage/admin/versions')
        return route.fulfill({ json: [{ id: 1, active: true }] })
      if (path === '/manage/admin/upstreams') return route.fulfill({ json: [] })
      if (path === '/manage/admin/change-sets/plan-mock/test')
        return route.fulfill({ json: { passed: true } })
      if (path === '/manage/admin/change-sets/plan-mock/review')
        return route.fulfill({ json: { revision: 'reviewed' } })
      if (path === '/manage/admin/change-sets/plan-mock/mock')
        return route.fulfill({
          json: {
            url: 'https://example.test/mock',
            token: 'mock-test-token',
            method: 'GET',
            expires_at: '2030-01-01T00:00:00Z',
          },
        })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#bundles')
    await page.getByRole('button', { name: 'Review', exact: true }).click()
    const review = page.getByRole('dialog', { name: 'Review Mock example', exact: true })
    await review
      .getByLabel('Asserted test case for Orders', { exact: true })
      .fill('{"input":{},"expected_upstream":{}}')
    await review.getByRole('button', { name: 'Run candidate test', exact: true }).click()
    await review.getByRole('button', { name: 'Review tested changes', exact: true }).click()
    await review.getByRole('button', { name: 'Issue mock credential', exact: true }).click()
    await review.getByLabel('Mock credential', { exact: true }).waitFor()
    await page.evaluate(() => document.querySelector('button[aria-label="Refresh"]').click())
    await review.waitFor({ state: 'hidden' })
    const rescue = page.getByRole('dialog', { name: 'Mock credential', exact: true })
    const token = rescue.getByLabel('Mock credential', { exact: true })
    await rescue.getByRole('button', { name: 'Show Mock credential', exact: true }).click()
    assert.equal(await token.inputValue(), 'mock-test-token')
    assert.equal(await token.getAttribute('type'), 'text')
    await token.focus()
    await page.keyboard.press('ControlOrMeta+A')
    assert.equal(
      await token.evaluate(
        (input) => input.selectionStart === 0 && input.selectionEnd === input.value.length,
      ),
      true,
    )
    page.once('dialog', (prompt) => prompt.dismiss())
    await rescue.getByRole('button', { name: 'Close', exact: true }).click()
    assert.equal(await token.inputValue(), 'mock-test-token')
    page.once('dialog', (prompt) => prompt.accept())
    await rescue.getByRole('button', { name: 'Close', exact: true }).click()
    await rescue.waitFor({ state: 'hidden' })
    await page.getByRole('link', { name: 'Sign in', exact: true }).waitFor()
    console.log('PASS bundle mock credential remains accessible before reauthentication')
  } finally {
    await page.context().close()
  }
}

async function checkTargetUpstreamChanges(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const plan = {
    id: 'plan-target',
    name: 'Target example',
    revision: 'revision',
    status: 'planned',
    base_version_id: 1,
    expires_at: '2030-01-01T00:00:00Z',
    changes: [
      {
        key: 'orders',
        action: 'create',
        method: 'GET',
        path: '/orders',
        source_upstream: 'source',
        target_upstream: 'target',
      },
    ],
    candidates: [
      { api_id: 'api1', name: 'Orders', definition: { public_response: { format: 'json' } } },
    ],
  }
  const upstreams = [
    {
      id: 'target-id',
      identifier: 'target',
      name: 'Target',
      enabled: true,
      published: true,
      published_config: { revision: 'r1', host: 'target.test' },
    },
    {
      id: 'other-id',
      identifier: 'other',
      name: 'Other',
      enabled: true,
      published: true,
      published_config: { revision: 'r1', host: 'other.test' },
    },
  ]
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/change-sets') return route.fulfill({ json: [plan] })
      if (path === '/manage/admin/versions')
        return route.fulfill({ json: [{ id: 1, active: true }] })
      if (path === '/manage/admin/upstreams') return route.fulfill({ json: upstreams })
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#bundles')
    await page.getByRole('button', { name: 'Review', exact: true }).click()
    const review = page.getByRole('dialog', { name: 'Review Target example', exact: true })
    const sample = review.getByLabel('Asserted test case for Orders', { exact: true })
    await sample.fill('{"input":{}}')
    upstreams[1].published_config.revision = 'r2'
    let loaded = page.waitForResponse(
      (response) => new URL(response.url()).pathname === '/manage/admin/upstreams',
    )
    await page.evaluate(() => document.querySelector('button[aria-label="Refresh"]').click())
    await loaded
    await review
      .getByRole('button', { name: 'Run candidate test', exact: true })
      .waitFor({ state: 'visible' })
    await page.waitForFunction(
      () => !document.querySelector('.page-title button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await review.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      false,
    )
    assert.equal(await sample.inputValue(), '{"input":{}}')
    upstreams[0].published_config.revision = 'r2'
    loaded = page.waitForResponse(
      (response) => new URL(response.url()).pathname === '/manage/admin/upstreams',
    )
    await page.evaluate(() => document.querySelector('button[aria-label="Refresh"]').click())
    await loaded
    await review
      .getByText(
        'The target release, import plan, or upstream mapping changed. Close this review and preview again.',
      )
      .waitFor()
    assert.equal(
      await review.getByRole('button', { name: 'Run candidate test', exact: true }).isDisabled(),
      true,
    )
    assert.equal(await sample.inputValue(), '{"input":{}}')
    console.log('PASS bundle review ignores unrelated upstream changes and detects target changes')
  } finally {
    await page.context().close()
  }
}
