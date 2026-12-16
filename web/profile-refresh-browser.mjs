import assert from 'node:assert/strict'

export async function checkProfileRefresh(browser, origin) {
  for (const kind of ['auth', 'inbound']) {
    const page = await browser.newPage({ locale: 'en-US' })
    let childStatus = 200
    let release, started
    let writes = 0
    const upstream = {
      id: 'up1',
      name: 'Origin',
      identifier: 'origin',
      host: 'example.test',
      port: 443,
      scheme: 'https',
      enabled: true,
      published: false,
      published_config: null,
      caller_identity: { type: 'none' },
      authentication: { type: 'none' },
      referenced_apis: [],
      has_active_credential: false,
      allow_cidrs: [],
    }
    const segment = kind === 'auth' ? 'auth-profiles' : 'webhook-profiles'
    const profile =
      kind === 'auth'
        ? { id: 'p1', name: 'Example profile', kind: 'basic', enabled: true }
        : { id: 'p1', name: 'Example profile', key: 'example', enabled: true, versions: [] }
    try {
      await page.route('**/manage/**', async (route) => {
        const req = route.request(),
          path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (path === '/manage/admin/upstreams') return route.fulfill({ json: [upstream] })
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        if (path.endsWith('/' + segment)) {
          if (req.method() === 'POST') {
            writes++
            childStatus = 503
            return route.fulfill({ json: profile })
          }
          if (childStatus === 999) {
            await new Promise((resolve) => {
              release = resolve
              started()
            })
            return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
          }
          return childStatus === 200
            ? route.fulfill({ json: [profile] })
            : route.fulfill({ status: childStatus, json: { message: 'Unavailable' } })
        }
        if (req.method() !== 'GET') writes++
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#upstreams')
      await page.getByRole('button', { name: 'Manage', exact: true }).click()
      const label = kind === 'auth' ? 'Authentication credentials' : 'Inbound webhook profiles'
      await page.getByRole('button', { name: label, exact: true }).click()
      const dialog = page.getByRole('dialog', { name: label, exact: true })
      const name = dialog.getByLabel('Name', { exact: true })
      await name.fill('First profile')
      if (kind === 'inbound')
        await dialog.getByLabel('Profile key', { exact: true }).fill('first-profile')
      await dialog
        .getByRole('button', {
          name: kind === 'auth' ? 'Create credential profile' : 'Add signing profile',
          exact: true,
        })
        .click()
      await dialog.getByText(/Data is updating or may be out of date/).waitFor()
      await name.fill('Preserved draft')
      childStatus = 401
      await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
      await name.waitFor({ state: 'hidden' })
      const held = new Promise((resolve) => {
        started = resolve
      })
      childStatus = 999
      await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
      await held
      assert.equal(await name.isVisible(), false)
      release()
      await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).waitFor()
      assert.equal(await name.isVisible(), false)
      childStatus = 200
      await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
      await name.waitFor({ state: 'visible' })
      assert.equal(await name.inputValue(), 'Preserved draft')
      assert.equal(writes, 1)
    } finally {
      release?.()
      await page.context().close()
    }
  }
  console.log('PASS child profile refresh and permission recovery')
}
