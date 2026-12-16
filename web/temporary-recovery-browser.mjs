import assert from 'node:assert/strict'

export async function checkTemporaryRecovery(browser, origin) {
  for (const kind of ['developer', 'operator']) {
    const page = await browser.newPage({ locale: 'en-US' })
    const email = 'person@example.test'
    const developer = {
      id: 'person',
      name: 'Example developer',
      email,
      kind: 'individual',
      note: '',
      contact: '',
      phone: '',
      api_ids: [],
      applications: [],
      application_count: 0,
      enabled: true,
      account_enabled: true,
      must_change_password: true,
      grant_generation: 1,
      created_at: '2025-01-01T00:00:00Z',
    }
    const operator = {
      id: 'person',
      email,
      enabled: true,
      scopes: [],
      permissions: [],
      must_change_password: true,
    }
    const base =
      kind === 'developer' ? '/manage/admin/developers' : '/manage/admin/operator-accounts'
    let created = false
    let creates = 0
    let resets = 0
    let reads = 0
    try {
      await page.route('**/manage/**', async (route) => {
        const request = route.request()
        const path = new URL(request.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { id: 'admin', role: 'admin', email: 'admin@example.test' },
          })
        if (path === base && request.method() === 'POST') {
          creates++
          if (creates === 1) return route.fulfill({ status: 409, json: { message: 'Conflict' } })
          created = true
          return route.abort('failed')
        }
        if (path === base + '/person/account' && request.method() === 'POST') {
          resets++
          if (resets === 1) return route.fulfill({ status: 409, json: { message: 'Conflict' } })
          return route.fulfill({ status: 503, json: { message: 'Unavailable' } })
        }
        if (path === base && request.method() === 'GET') {
          reads++
          return route.fulfill({
            json: created ? [kind === 'developer' ? developer : operator] : [],
          })
        }
        if (kind === 'developer' && path === base + '/person') {
          reads++
          return route.fulfill({ json: developer })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + (kind === 'developer' ? '/#developers' : '/#operators'))
      await page
        .getByRole('button', {
          name: kind === 'developer' ? 'Create developer' : 'Create operator',
          exact: true,
        })
        .first()
        .click()
      const editor = page.getByRole('dialog', {
        name: kind === 'developer' ? 'Create developer' : 'Create operator',
        exact: true,
      })
      if (kind === 'developer')
        await editor.getByLabel('Name', { exact: true }).fill('Example developer')
      await editor.getByLabel('Sign-in email', { exact: true }).fill(email)
      const submit = editor.getByRole('button', {
        name: kind === 'developer' ? 'Create and generate password' : 'Save',
        exact: true,
      })
      await submit.click()
      await editor.getByRole('alert').waitFor()
      assert.equal(
        await page.getByRole('dialog', { name: 'Check the account before continuing' }).count(),
        0,
      )
      await submit.click()
      const recovery = page.getByRole('dialog', {
        name: 'Check the account before continuing',
        exact: true,
      })
      await recovery.getByText(email, { exact: true }).waitFor()
      await recovery.getByText(/account may have been created/).waitFor()
      if (kind === 'developer')
        assert.equal(await page.getByText('Developer created', { exact: true }).count(), 0)
      assert.equal(creates, 2)
      assert.ok(reads >= 2)
      await recovery.getByRole('button', { name: 'Close', exact: true }).click()
      if (kind === 'developer')
        await page
          .getByRole('button', {
            name: `Manage developer Example developer (${email})`,
            exact: true,
          })
          .click()
      await page
        .getByRole('button', {
          name: kind === 'developer' ? 'Reset password' : `Reset password for ${email}`,
          exact: true,
        })
        .click()
      const reset = page.getByRole('dialog', {
        name: kind === 'developer' ? 'Reset developer password' : 'Reset password',
        exact: true,
      })
      const confirm = reset.getByRole('button', {
        name: kind === 'developer' ? 'Generate temporary password' : 'Reset password',
        exact: true,
      })
      await confirm.click()
      await reset.getByRole('alert').waitFor()
      assert.equal(await recovery.count(), 0)
      const readsBeforeReset = reads
      await confirm.click()
      await recovery.getByText(/password may have been reset/).waitFor()
      await recovery.getByText(email, { exact: true }).waitFor()
      assert.equal(resets, 2)
      assert.ok(reads > readsBeforeReset)
      await recovery.getByRole('button', { name: 'Close', exact: true }).click()
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS uncertain account creation and temporary password recovery')
}
