import assert from 'node:assert/strict'

export async function checkUpstreamReleaseRefresh(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  let versionsStatus = 403
  let release, started
  let writes = 0
  const upstream = {
    id: 'up1',
    identifier: 'origin',
    name: 'Origin',
    host: 'example.test',
    port: 443,
    scheme: 'https',
    enabled: true,
    published: true,
    published_config: null,
    caller_identity: { type: 'none' },
    authentication: { type: 'none' },
    referenced_apis: [],
    has_active_credential: true,
    allow_cidrs: [],
  }
  try {
    await page.route('**/manage/**', async (route) => {
      const req = route.request(),
        path = new URL(req.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/upstreams') return route.fulfill({ json: [upstream] })
      if (path.endsWith('/gateway-status'))
        return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
      if (path.endsWith('/versions') && versionsStatus === 999) {
        await new Promise((resolve) => {
          release = resolve
          started()
        })
        return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
      }
      if (path.endsWith('/versions'))
        return versionsStatus === 200
          ? route.fulfill({
              json: [
                {
                  id: 1,
                  active: false,
                  created_at: '2025-01-01T00:00:00Z',
                  note: '',
                  config: upstream,
                },
              ],
            })
          : route.fulfill({ status: versionsStatus, json: { message: 'Unavailable' } })
      if (req.method() !== 'GET') writes++
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#upstreams')
    await page.getByRole('button', { name: 'Manage', exact: true }).click()
    await page.getByRole('button', { name: 'Roll back upstream', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Roll back upstream', exact: true })
    await dialog.getByText(/Data is updating or may be out of date/).waitFor()
    await dialog.getByText('Unavailable', { exact: true }).waitFor()
    assert.equal(await dialog.getByText('Origin', { exact: true }).isVisible(), false)
    assert.equal(
      await dialog.getByRole('button', { name: 'Confirm rollback', exact: true }).count(),
      0,
    )
    const held = new Promise((resolve) => {
      started = resolve
    })
    versionsStatus = 999
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await held
    assert.equal(await dialog.getByText('Origin', { exact: true }).isVisible(), false)
    release()
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).waitFor()
    assert.equal(await dialog.getByText('Origin', { exact: true }).isVisible(), false)
    versionsStatus = 200
    await dialog.getByRole('button', { name: 'Retry refresh', exact: true }).click()
    await dialog.getByLabel('Previous release', { exact: true }).waitFor()
    assert.equal(writes, 0)
    console.log('PASS upstream release versions permission recovery')
  } finally {
    release?.()
    await page.context().close()
  }
}
