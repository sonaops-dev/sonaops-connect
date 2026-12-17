import assert from 'node:assert/strict'

export async function checkPortalOnboarding(browser, origin) {
  await checkDeferredCreation(browser, origin)
  await checkAbandonedIntent(browser, origin, false)
  await checkAbandonedIntent(browser, origin, true)
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let finishCreate
  let notifyStarted
  let failRefresh = false
  let failInitial = true
  let createdExists = false
  let holdRefresh = false
  let finishRefresh
  let notifyRefreshStarted
  const refreshStarted = new Promise((resolve) => {
    notifyRefreshStarted = resolve
  })
  const started = new Promise((resolve) => {
    notifyStarted = resolve
  })
  const created = {
    id: 'app-1',
    developer_id: 'dev',
    name: 'New application',
    description: '',
    enabled: true,
    api_ids: [],
    ip_allowlist: [],
    created_at: '2025-01-01T00:00:00Z',
  }
  try {
    await page.route('**/manage/**', async (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/applications' && request.method() === 'POST') {
        await new Promise((resolve) => {
          finishCreate = resolve
          notifyStarted()
        })
        failRefresh = true
        createdExists = true
        return route.fulfill({ status: 201, json: created })
      }
      if (path === '/manage/portal/applications' && failInitial)
        return route.fulfill({ status: 503, json: { message: 'Initial application load failed' } })
      if (path === '/manage/portal/applications' && holdRefresh)
        await new Promise((resolve) => {
          finishRefresh = resolve
          notifyRefreshStarted()
        })
      if (path === '/manage/portal/applications' && failRefresh)
        return route.fulfill({ status: 503, json: { message: 'Application list unavailable' } })
      if (path === '/manage/portal/applications')
        return route.fulfill({ json: createdExists ? [created] : [] })
      return route.fulfill({ json: [] })
    })
    await page.route('**/auth/apps/app-1/credentials', (route) => route.fulfill({ json: [] }))
    await page.goto(origin + '/#applications')
    await page.getByText('Initial application load failed', { exact: true }).waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Create application', exact: true }).count(),
      0,
    )
    failInitial = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('No applications yet', { exact: true }).waitFor()
    holdRefresh = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await refreshStarted
    assert.equal(await page.getByText('No applications yet', { exact: true }).isVisible(), true)
    assert.equal(
      await page.getByRole('button', { name: 'Refresh', exact: true }).isDisabled(),
      true,
    )
    holdRefresh = false
    finishRefresh()
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"].arco-btn-loading'),
    )
    await page.getByRole('button', { name: 'Create application', exact: true }).first().click()
    const editor = page.getByRole('dialog', { name: 'Create application', exact: true })
    const name = editor.getByLabel('Application name', { exact: true })
    await name.fill('New application')
    await editor.getByRole('button', { name: 'Save application', exact: true }).click()
    await started
    assert.equal(await name.evaluate((element) => !!element.closest('[inert]')), true)
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.waitForFunction(() => location.hash === '#applications')
    assert.equal(
      await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
      }),
      true,
    )
    finishCreate()
    await editor.waitFor({ state: 'detached' })
    await page.getByText('Application list unavailable', { exact: true }).waitFor()
    await page
      .getByText(
        'Application New application created. Generate a credential to request an access token.',
        { exact: true },
      )
      .waitFor()
    await page
      .getByText(
        'No APIs are selected for this application yet. Add API access before making a request.',
        { exact: true },
      )
      .waitFor()
    const credentials = page.getByRole('button', {
      name: 'Generate application credentials',
      exact: true,
    })
    assert.equal(await credentials.isDisabled(), true)
    failRefresh = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page
      .getByText('Application list unavailable', { exact: true })
      .waitFor({ state: 'detached' })
    await credentials.click()
    const credentialDialog = page.getByRole('dialog', {
      name: 'Application credentials',
      exact: true,
    })
    await credentialDialog.waitFor()
    await credentialDialog.getByRole('button', { name: 'Close', exact: true }).click()
    createdExists = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page
      .getByText(
        'This application is no longer in the current list. Refresh or contact your administrator.',
        {
          exact: true,
        },
      )
      .waitFor()
    assert.equal(await credentials.isDisabled(), true)
    console.log('PASS portal application creation, pending protection and credential next step')
  } finally {
    await page.context().close()
  }
}

async function checkDeferredCreation(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let releaseFirst
  let releaseRetry
  let notifyFirst
  let notifyRetry
  const firstStarted = new Promise((resolve) => {
    notifyFirst = resolve
  })
  const retryStarted = new Promise((resolve) => {
    notifyRetry = resolve
  })
  let catalogRequests = 0
  let createRequests = 0
  try {
    await page.route('**/manage/**', async (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/overview')
        return route.fulfill({ json: { applications: 0, apis: 1, calls: 0, errors: 0 } })
      if (path === '/manage/portal/applications' && request.method() === 'POST') {
        createRequests++
        return route.fulfill({ status: 500, json: { message: 'Unexpected create' } })
      }
      if (path === '/manage/portal/catalog') {
        catalogRequests++
        if (catalogRequests === 1) {
          await new Promise((resolve) => {
            releaseFirst = resolve
            notifyFirst()
          })
          return route.fulfill({ status: 503, json: { message: 'API scope unavailable' } })
        }
        await new Promise((resolve) => {
          releaseRetry = resolve
          notifyRetry()
        })
        return route.fulfill({
          json: [
            {
              id: 'api1',
              name: 'Example API',
              group_id: 'group1',
              method: 'GET',
              path: '/api/example',
            },
          ],
        })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#overview')
    await page.getByRole('heading', { name: 'Make your first API request' }).waitFor()
    await page.getByRole('button', { name: 'Create application', exact: true }).click()
    await firstStarted
    assert.equal(await page.getByRole('dialog', { name: 'Create application' }).count(), 0)
    assert.equal(createRequests, 0)
    releaseFirst()
    await page.getByText('API scope unavailable', { exact: true }).waitFor()
    assert.equal(await page.getByRole('dialog', { name: 'Create application' }).count(), 0)
    assert.equal(
      await page.getByRole('button', { name: 'Save application', exact: true }).count(),
      0,
    )
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await retryStarted
    assert.equal(await page.getByRole('dialog', { name: 'Create application' }).count(), 0)
    releaseRetry()
    const dialog = page.getByRole('dialog', { name: 'Create application', exact: true })
    await dialog.waitFor()
    await dialog.getByText('API scope', { exact: true }).click()
    const availableApi = dialog.getByRole('checkbox', {
      name: 'Example API GET /api/example (api1)',
      exact: true,
    })
    await availableApi.locator('..').click()
    assert.equal(await availableApi.isChecked(), true)
    assert.equal(createRequests, 0)
    console.log('PASS deferred application creation after scope load and retry')
  } finally {
    await page.context().close()
  }
}

async function checkAbandonedIntent(browser, origin, failBeforeLeaving) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let releaseInitial
  let notifyInitial
  let requests = 0
  const initialStarted = new Promise((resolve) => {
    notifyInitial = resolve
  })
  try {
    await page.route('**/manage/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { id: 'dev', email: 'dev@example.test', role: 'developer' } })
      if (path === '/manage/portal/overview')
        return route.fulfill({ json: { applications: 0, apis: 1, calls: 0, errors: 0 } })
      if (path === '/manage/portal/catalog') {
        requests++
        if (requests === 1) {
          await new Promise((resolve) => {
            releaseInitial = resolve
            notifyInitial()
          })
          return route
            .fulfill({ status: 503, json: { message: 'API scope unavailable' } })
            .catch(() => {})
        }
        return route.fulfill({
          json: [
            {
              id: 'api1',
              name: 'Example API',
              group_id: 'group1',
              method: 'GET',
              path: '/api/example',
            },
          ],
        })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#overview')
    await page.getByRole('button', { name: 'Create application', exact: true }).click()
    await initialStarted
    if (failBeforeLeaving) {
      releaseInitial()
      await page.getByText('API scope unavailable', { exact: true }).waitFor()
    }
    await page.goBack()
    await page.getByRole('heading', { name: 'Make your first API request' }).waitFor()
    if (!failBeforeLeaving) releaseInitial()
    await page.goForward()
    await page.getByRole('button', { name: 'Create application', exact: true }).first().waitFor()
    assert.equal(await page.getByRole('dialog', { name: 'Create application' }).count(), 0)
  } finally {
    await page.context().close()
  }
}
