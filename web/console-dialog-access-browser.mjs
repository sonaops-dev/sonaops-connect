import assert from 'node:assert/strict'

export async function checkConsoleDialogAccess(browser, origin) {
  for (const kind of ['groups', 'schemas', 'applications', 'operators', 'developers']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let denied = false
    const group = { id: 'group-1', name: 'Protected group', key: 'group', description: 'private' }
    const schema = {
      id: 'schema-1',
      name: 'Protected schema',
      key: 'schema',
      description: '',
      generation: 1,
      definition: { type: 'string' },
    }
    const app = {
      id: 'app-1',
      developer_id: 'dev-1',
      developer_name: 'Protected developer',
      name: 'Protected app',
      enabled: true,
      ip_allowlist: [],
      api_ids: [],
      created_at: '2025-01-01T00:00:00Z',
    }
    const operator = {
      id: 'op-1',
      email: 'protected@example.test',
      enabled: true,
      scopes: [],
      permissions: [],
      must_change_password: false,
    }
    const developer = {
      id: 'dev-1',
      name: 'Protected developer',
      kind: 'individual',
      note: '',
      contact: '',
      phone: '',
      email: 'developer@example.test',
      api_ids: [],
      applications: [],
      application_count: 0,
      enabled: true,
      account_enabled: true,
      must_change_password: false,
      created_at: '2025-01-01T00:00:00Z',
      grant_generation: 1,
    }
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        const lists = {
          '/manage/admin/groups': [group],
          '/manage/admin/schemas': [schema],
          '/manage/admin/applications': [app],
          '/manage/admin/operator-accounts': [operator],
          '/manage/admin/developers': [developer],
        }
        if (path === '/manage/admin/' + (kind === 'operators' ? 'operator-accounts' : kind))
          return denied
            ? route.fulfill({ status: 403, json: { message: 'Denied' } })
            : route.fulfill({ json: lists[path] })
        if (path === '/manage/admin/schemas/schema-1/impact')
          return route.fulfill({ json: { api_ids: [], schema_keys: [] } })
        if (path === '/manage/admin/developers/dev-1') return route.fulfill({ json: developer })
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#' + kind)
      if (kind === 'developers')
        await page.getByRole('button', { name: /Manage developer Protected developer/ }).click()
      const action =
        kind === 'schemas'
          ? `Inspect / edit ${schema.name} (${schema.key})`
          : kind === 'operators'
            ? `Edit operation scopes for ${operator.email}`
            : kind === 'developers'
              ? 'Edit developer'
              : kind === 'groups'
                ? `Edit ${group.name} (${group.id})`
                : `Edit application ${app.name} (${app.id})`
      await page.getByRole('button', { name: action, exact: true }).first().click()
      const dialogName =
        kind === 'groups'
          ? 'Edit API group'
          : kind === 'schemas'
            ? 'Shared schema'
            : kind === 'applications'
              ? 'Edit application'
              : kind === 'developers'
                ? 'Edit developer'
                : 'Edit operation scopes'
      const dialog = page.getByRole('dialog', { name: dialogName, exact: true })
      await dialog.waitFor()
      if (kind !== 'operators')
        await dialog.getByLabel('Name', { exact: true }).fill('Preserved draft')
      denied = true
      await page
        .getByRole('button', { name: 'Refresh', exact: true })
        .evaluate((button) => button.click())
      await page.getByText('You no longer have permission to view this data.').waitFor()
      await dialog.waitFor({ state: 'hidden' })
      denied = false
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await dialog.waitFor({ state: 'visible' })
      if (kind !== 'operators')
        assert.equal(
          await dialog.getByLabel('Name', { exact: true }).inputValue(),
          'Preserved draft',
        )
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS console dialogs hide on access loss and restore drafts')
}
