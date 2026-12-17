import assert from 'node:assert/strict'

export async function checkResourceRowActions(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  const groups = [1, 2].map((i) => ({
    id: `group-${i}`,
    key: `group_${i}`,
    name: 'Same name',
    description: '',
  }))
  const schemas = [1, 2].map((i) => ({
    id: `schema-${i}`,
    key: `schema_${i}`,
    name: 'Same name',
    definition: { type: 'string' },
    generation: 1,
  }))
  const applications = [1, 2].map((i) => ({
    id: `app-${i}`,
    name: 'Same name',
    developer_id: 'dev',
    enabled: true,
    ip_allowlist: [],
  }))
  const upstreams = [1, 2].map((i) => ({
    id: `upstream-${i}`,
    identifier: `upstream_${i}`,
    name: 'Same name',
    host: 'example.test',
    port: 443,
    scheme: 'https',
    enabled: true,
    published: false,
    allow_cidrs: [],
    caller_identity: { type: 'none' },
    authentication: { type: 'none' },
  }))
  const clients = [1, 2].map((i) => ({
    id: `client-${i}`,
    client_id: `client_${i}`,
    name: 'Same name',
    enabled: true,
    allow_rest: true,
    allow_mcp: false,
    scopes: [],
    allowed_cidrs: [],
  }))
  const apis = [1, 2].map((i) => ({
    id: `api-${i}`,
    name: 'Same name',
    method: 'GET',
    path: '/api/example',
    group_id: 'group-1',
    upstream_id: 'upstream-1',
    public_request: { format: 'none' },
    public_response: { format: 'json' },
  }))
  try {
    await page.route('**/manage/**', (route) => {
      const path = new URL(route.request().url()).pathname
      const lists = {
        '/manage/admin/groups': groups,
        '/manage/admin/schemas': schemas,
        '/manage/admin/applications': applications,
        '/manage/admin/upstreams': upstreams,
        '/manage/admin/management-clients': clients,
        '/manage/admin/apis': apis,
      }
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/management-endpoints')
        return route.fulfill({ json: { origin: 'https://example.test' } })
      return route.fulfill({ json: lists[path] ?? [] })
    })
    for (const [hash, labels] of [
      ['groups', ['Edit Same name (group-1)', 'Edit Same name (group-2)']],
      [
        'schemas',
        [
          'Inspect / edit Same name (schema_1)',
          'Inspect / edit Same name (schema_2)',
          'Publish schema revision Same name (schema_2)',
        ],
      ],
      ['applications', ['Edit application Same name (app-1)', 'Disable Same name (app-2)']],
      ['upstreams', ['Manage Same name (upstream_1)', 'Manage Same name (upstream_2)']],
      ['management-clients', ['Edit Same name (client_1)', 'Credentials Same name (client_2)']],
      [
        'apis',
        [
          'Edit Same name (GET /api/example · api-1)',
          'Test API Same name (GET /api/example · api-2)',
          'More actions for Same name (GET /api/example · api-2)',
        ],
      ],
    ]) {
      await page.goto(`${origin}/#${hash}`)
      for (const label of labels)
        await page.getByRole('button', { name: label, exact: true }).waitFor()
    }
    await page.goto(`${origin}/#management-clients`)
    const request = page.waitForResponse(
      (response) =>
        new URL(response.url()).pathname ===
        '/manage/admin/management-clients/client-2/credentials',
    )
    await page
      .getByRole('button', { name: 'Credentials Same name (client_2)', exact: true })
      .click()
    assert.equal((await request).status(), 200)
    console.log(
      'PASS resource row actions distinguish duplicate names and select the intended client',
    )
  } finally {
    await page.context().close()
  }
}
