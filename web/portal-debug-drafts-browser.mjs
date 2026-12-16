import assert from 'node:assert/strict'

export async function checkPortalDebugDrafts(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const catalog = ['one', 'two'].map((id) => ({
    id,
    name: id,
    method: 'GET',
    path: '/api/' + id,
    public_request: { format: 'none' },
    public_response: { mode: 'single', format: 'json', status: 200 },
  }))
  let notifyStarted
  let failCatalog = true
  let removeSelected = false
  let holdCatalog = false
  let finishCatalog
  let notifyCatalogStarted
  const catalogStarted = new Promise((resolve) => {
    notifyCatalogStarted = resolve
  })
  const started = new Promise((resolve) => {
    notifyStarted = resolve
  })
  try {
    await page.route('**/manage/**', async (route) => {
      const path = new URL(route.request().url()).pathname
      if (path.endsWith('/catalog') && failCatalog)
        return route.fulfill({ status: 503, json: { message: 'Catalog unavailable' } })
      if (path.endsWith('/catalog') && holdCatalog)
        await new Promise((resolve) => {
          finishCatalog = resolve
          notifyCatalogStarted()
        })
      const data =
        path === '/manage/session'
          ? { id: 'dev', email: 'dev@example.test', role: 'developer' }
          : path.endsWith('/catalog')
            ? catalog.filter((api) => !removeSelected || api.id !== 'one')
            : []
      return route.fulfill({ json: data })
    })
    await page.route('**/api/one**', async (route) => {
      notifyStarted()
      await new Promise((resolve) => setTimeout(resolve, 3000))
      await route.fulfill({ json: { code: 'OK' } }).catch(() => {})
    })
    await page.goto(origin + '/#debug?api=one')
    await page.getByText('Catalog unavailable', { exact: true }).waitFor()
    failCatalog = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('Catalog unavailable', { exact: true }).waitFor({ state: 'detached' })
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    await page.getByText('Authentication', { exact: true }).click()
    await page.getByLabel('Bearer token', { exact: true }).fill('example-token')
    await page.getByText('Parameters', { exact: true }).click()
    await page.getByLabel('Query parameters').fill('q=first')
    holdCatalog = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await catalogStarted
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      true,
    )
    assert.equal(
      await page.getByRole('button', { name: 'Refresh', exact: true }).isDisabled(),
      true,
    )
    holdCatalog = false
    finishCatalog()
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"].arco-btn-loading'),
    )
    assert.equal(
      await page.evaluate(() => {
        const e = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(e)
        return e.defaultPrevented
      }),
      true,
    )
    await page.getByLabel('API', { exact: true }).first().click()
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.locator('.arco-select-option:visible').filter({ hasText: '/api/two' }).click()
    assert.match(await page.getByLabel('API', { exact: true }).first().innerText(), /\/api\/one/)
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.evaluate(() => {
      location.hash = '#debug?api=two'
    })
    await page.waitForFunction(() => location.hash === '#debug?api=one')
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    failCatalog = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('Catalog unavailable', { exact: true }).waitFor()
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      true,
    )
    failCatalog = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('Catalog unavailable', { exact: true }).waitFor({ state: 'detached' })
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
    )
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isEnabled(),
      true,
    )
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.waitForFunction(() => location.hash === '#debug?api=one')
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    await page.getByRole('button', { name: 'Send request', exact: true }).click()
    await started
    let warning = ''
    page.once('dialog', (dialog) => {
      warning = dialog.message()
      return dialog.dismiss()
    })
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.waitForFunction(() => location.hash === '#debug?api=one')
    assert.match(warning, /server may continue/i)
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    removeSelected = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page
      .getByText('This API is unavailable in the debugger. Select an available API to continue.')
      .waitFor()
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=first')
    assert.equal(await page.getByRole('button', { name: 'Stop', exact: true }).isVisible(), true)
    await page.getByRole('button', { name: 'Stop', exact: true }).click()
    await page.getByRole('button', { name: 'Stop', exact: true }).waitFor({ state: 'detached' })
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      true,
    )
    await page.getByLabel('API', { exact: true }).first().click()
    page.once('dialog', (dialog) => dialog.accept())
    await page.locator('.arco-select-option:visible').filter({ hasText: '/api/two' }).click()
    assert.match(await page.getByLabel('API', { exact: true }).first().innerText(), /\/api\/two/)
    assert.equal(await page.getByLabel('Query parameters').inputValue(), '')
    await page.getByText('Authentication', { exact: true }).click()
    assert.equal(
      await page.getByLabel('Bearer token', { exact: true }).inputValue(),
      'example-token',
    )
    console.log('PASS portal debugger draft and running request protection')
  } finally {
    await page.context().close()
  }
  await checkPortalDebugHistory(browser, origin)
}

export async function checkPortalDebugTaskContext(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  let version = 'v1'
  let displayName = 'Original name'
  let required = false
  let granted = true
  let finishRequest
  let notifyStarted
  let started = new Promise((resolve) => {
    notifyStarted = resolve
  })
  const task = (id, role, currentVersion) => ({
    id,
    name: id === 'task' ? displayName : id,
    description: displayName,
    group: displayName,
    method: 'GET',
    path: '/api/' + id,
    public_request: {
      format: 'none',
      query: { filter: { schema: { type: 'string', description: displayName }, required } },
    },
    public_response: { mode: 'single', format: 'json', status: 200 },
    task: {
      family: 'jobs',
      version: currentVersion,
      role,
      result_mode: 'json',
      retry_after_seconds: 1,
      status_retention_seconds: 60,
    },
  })
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const data =
        path === '/manage/session'
          ? { id: 'dev', email: 'dev@example.test', role: 'developer' }
          : path.endsWith('/catalog')
            ? [task('task', 'status', version), task('peer', 'result', 'v1')]
            : path.endsWith('/applications')
              ? [{ id: 'app1', enabled: true, api_ids: granted ? ['task', 'peer'] : [] }]
              : []
      return route.fulfill({ json: data })
    })
    await page.route('**/api/task**', async (route) => {
      await new Promise((resolve) => {
        finishRequest = resolve
        notifyStarted()
      })
      await route
        .fulfill({ json: { code: 'OK', data: { task_id: 'old-task', state: 'running' } } })
        .catch(() => {})
    })
    await page.goto(origin + '/#debug?api=task')
    await page.getByText('Authentication', { exact: true }).click()
    await page
      .getByLabel('Bearer token', { exact: true })
      .fill('x.' + Buffer.from(JSON.stringify({ sub: 'app1' })).toString('base64url') + '.x')
    const bearer = await page.getByLabel('Bearer token', { exact: true }).inputValue()
    required = true
    const refreshed = page.waitForResponse((response) =>
      new URL(response.url()).pathname.endsWith('/catalog'),
    )
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await refreshed
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"].arco-btn-loading'),
    )
    assert.equal(await page.getByText('This API has changed.', { exact: false }).count(), 0)
    assert.equal(await page.getByLabel('Bearer token', { exact: true }).inputValue(), bearer)
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      false,
    )
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.evaluate(() => {
      location.hash = '#catalog'
    })
    await page.waitForFunction(() => location.hash === '#debug?api=task')
    assert.equal(await page.getByLabel('Bearer token', { exact: true }).inputValue(), bearer)
    required = false
    const restored = page.waitForResponse((response) =>
      new URL(response.url()).pathname.endsWith('/catalog'),
    )
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await restored
    await page.waitForFunction(
      () => !document.querySelector('button[aria-label="Refresh"].arco-btn-loading'),
    )
    await page.getByText('Parameters', { exact: true }).click()
    await page.getByLabel('Query parameters').fill('q=old')
    await page.getByRole('button', { name: 'Send request', exact: true }).click()
    await started
    displayName = 'Renamed documentation'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByRole('button', { name: 'Refresh', exact: true }).waitFor({ state: 'visible' })
    assert.equal(await page.getByText('This API has changed.', { exact: false }).count(), 0)
    finishRequest()
    await page.getByText('HTTP 200', { exact: true }).waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      false,
    )
    started = new Promise((resolve) => {
      notifyStarted = resolve
    })
    await page.getByRole('button', { name: 'Send request', exact: true }).click()
    await started
    required = true
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('This API has changed.', { exact: false }).waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Use latest definition' }).isDisabled(),
      true,
    )
    assert.equal(await page.getByRole('button', { name: 'Stop', exact: true }).isVisible(), true)
    finishRequest()
    await page.getByText('HTTP 200', { exact: true }).waitFor()
    await page.getByText('old-task', { exact: true }).first().waitFor()
    assert.equal(await page.getByRole('button', { name: 'result', exact: true }).count(), 0)
    page.once('dialog', (dialog) => dialog.dismiss())
    await page.getByRole('button', { name: 'Use latest definition' }).click()
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=old')
    await page.getByText('old-task', { exact: true }).first().waitFor()
    page.once('dialog', (dialog) => dialog.accept())
    await page.getByRole('button', { name: 'Use latest definition' }).click()
    assert.equal(await page.getByLabel('Query parameters').inputValue(), '')
    assert.equal(await page.getByText('old-task', { exact: true }).count(), 0)
    await page.getByLabel('Query parameters').fill('q=version')
    version = 'v2'
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page.getByText('This API has changed.', { exact: false }).waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      true,
    )
    page.once('dialog', (dialog) => dialog.accept())
    await page.getByRole('button', { name: 'Use latest definition' }).click()
    granted = false
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await page
      .getByText(
        'Enter a bearer token for one of your applications authorized for this operation.',
        {
          exact: true,
        },
      )
      .waitFor()
    assert.equal(
      await page.getByRole('button', { name: 'Send request', exact: true }).isDisabled(),
      true,
    )
    console.log('PASS task context isolation on API and authorization changes')
  } finally {
    await page.context().close()
  }
}

export async function checkPortalDebugHistory(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const catalog = ['one', 'two'].map((id) => ({
    id,
    name: id,
    method: 'GET',
    path: '/api/' + id,
    public_request: { format: 'none' },
    public_response: { mode: 'single', format: 'json', status: 200 },
  }))
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const data =
        path === '/manage/session'
          ? { id: 'dev', email: 'dev@example.test', role: 'developer' }
          : path.endsWith('/catalog')
            ? catalog
            : []
      return route.fulfill({ json: data })
    })
    await page.goto(origin + '/#debug?api=one')
    await page.getByText('Authentication', { exact: true }).click()
    await page.getByLabel('Bearer token', { exact: true }).fill('example-token')
    await page.evaluate(() => {
      location.hash = '#debug?api=two'
    })
    await page.waitForURL('**/#debug?api=two')
    await page.getByText('/api/two', { exact: true }).waitFor()
    await page.evaluate(() => {
      location.hash = '#debug?api=one'
    })
    await page.waitForURL('**/#debug?api=one')
    await page.getByText('/api/one', { exact: true }).waitFor()
    await page.getByText('Parameters', { exact: true }).click()
    await page.getByLabel('Query parameters').fill('q=one')
    async function attempt(direction, accept, expected) {
      let prompts = 0
      const handled = new Promise((resolve, reject) =>
        page.once('dialog', async (dialog) => {
          try {
            prompts++
            assert.match(dialog.message(), /Choose another API/)
            await (accept ? dialog.accept() : dialog.dismiss())
            resolve()
          } catch (error) {
            reject(error)
          }
        }),
      )
      const traversal = (
        direction === 'back' ? page.goBack({ timeout: 1200 }) : page.goForward({ timeout: 1200 })
      ).catch(() => {})
      let timer
      try {
        await Promise.race([
          handled,
          new Promise((_, reject) => {
            timer = setTimeout(
              () => reject(new Error(`No confirmation for ${direction}, accept=${accept}`)),
              10000,
            )
          }),
        ])
      } finally {
        clearTimeout(timer)
      }
      await traversal
      await page.waitForTimeout(180)
      await page.waitForURL('**/' + expected)
      assert.equal(prompts, 1)
    }
    await attempt('back', false, '#debug?api=one')
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=one')
    await attempt('back', true, '#debug?api=two')
    await page.getByText('/api/two', { exact: true }).waitFor()
    await page.getByLabel('Query parameters').fill('q=two')
    await attempt('forward', false, '#debug?api=two')
    assert.equal(await page.getByLabel('Query parameters').inputValue(), 'q=two')
    await attempt('forward', true, '#debug?api=one')
    await page.getByText('/api/one', { exact: true }).waitFor()
    assert.equal(await page.getByLabel('Query parameters').inputValue(), '')
    await page.getByText('Authentication', { exact: true }).click()
    assert.equal(
      await page.getByLabel('Bearer token', { exact: true }).inputValue(),
      'example-token',
    )
    console.log('PASS debugger same-page history protection')
  } finally {
    await page.context().close()
  }
}
