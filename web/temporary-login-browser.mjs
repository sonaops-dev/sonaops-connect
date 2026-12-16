import assert from 'node:assert/strict'

export async function checkTemporaryLogin(browser, origin) {
  for (const kind of ['developer', 'operator']) {
    const page = await browser.newPage({ locale: 'en-US' })
    let finish
    let notifyStarted
    const started = new Promise((resolve) => {
      notifyStarted = resolve
    })
    try {
      await page.addInitScript(() => {
        window.testClipboard = { writes: [], deny: false }
        Object.defineProperty(navigator, 'clipboard', {
          configurable: true,
          value: {
            async writeText(value) {
              if (window.testClipboard.deny) throw new Error('Clipboard denied')
              window.testClipboard.writes.push(value)
            },
          },
        })
      })
      await page.route('**/manage/**', async (route) => {
        const req = route.request()
        const path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({
            json: { id: 'admin', role: 'admin', email: 'admin@example.test' },
          })
        const create =
          kind === 'developer' ? '/manage/admin/developers' : '/manage/admin/operator-accounts'
        if (path === create && req.method() === 'POST') {
          await new Promise((resolve) => {
            finish = resolve
            notifyStarted()
          })
          return route.fulfill({
            status: 201,
            json: {
              id: 'example',
              email: 'person@example.test',
              initial_password: 'temporary-test-secret',
              expires_at: '2030-01-01T00:00:00Z',
            },
          })
        }
        return route.fulfill({ json: [] })
      })
      const hash = kind === 'developer' ? '#developers' : '#operators'
      await page.goto(origin + '/' + hash)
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
      await editor.getByLabel('Sign-in email', { exact: true }).fill('person@example.test')
      await editor
        .getByRole('button', {
          name: kind === 'developer' ? 'Create and generate password' : 'Save',
          exact: true,
        })
        .click()
      await started
      assert.equal(await editor.getByLabel('Sign-in email', { exact: true }).isDisabled(), true)
      if (kind === 'developer')
        assert.equal(await editor.getByLabel('Name', { exact: true }).isDisabled(), true)
      await page.evaluate(() => {
        location.hash = '#apis'
      })
      await page.waitForFunction((expected) => location.hash === expected, hash)
      assert.equal(
        await page.evaluate(() => {
          const event = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(event)
          return event.defaultPrevented
        }),
        true,
      )
      finish()
      await page.getByText('temporary-test-secret', { exact: true }).waitFor()
      const dialog = page.getByRole('dialog', {
        name:
          kind === 'developer' ? 'Temporary developer credentials' : 'Initial operator credentials',
        exact: true,
      })
      assert.deepEqual(await page.evaluate(() => window.testClipboard.writes), [])
      await dialog.getByRole('button', { name: 'Copy Temporary password', exact: true }).click()
      await dialog.getByRole('status').getByText('Copied.', { exact: true }).waitFor()
      assert.deepEqual(await page.evaluate(() => window.testClipboard.writes), [
        'temporary-test-secret',
      ])
      await page.evaluate(() => {
        window.testClipboard.deny = true
      })
      await dialog.getByRole('button', { name: 'Copy Temporary password', exact: true }).click()
      await dialog
        .getByRole('status')
        .getByText('Copy unavailable. Focus the field below and use your copy shortcut.')
        .waitFor()
      await page.keyboard.press('Tab')
      const manual = dialog.getByLabel('Temporary password for manual copying')
      assert.equal(await manual.evaluate((input) => document.activeElement === input), true)
      assert.deepEqual(
        await manual.evaluate((input) => [input.selectionStart, input.selectionEnd]),
        [0, 'temporary-test-secret'.length],
      )
      assert.deepEqual(await page.evaluate(() => window.testClipboard.writes), [
        'temporary-test-secret',
      ])
      await page.getByText('temporary-test-secret', { exact: true }).waitFor()
      await page.evaluate(() => {
        Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
      })
      await dialog.getByRole('button', { name: 'Copy Temporary password', exact: true }).click()
      await dialog
        .getByRole('status')
        .getByText('Copy unavailable. Focus the field below and use your copy shortcut.')
        .waitFor()
      assert.deepEqual(await page.evaluate(() => window.testClipboard.writes), [
        'temporary-test-secret',
      ])
      await dialog.getByRole('button', { name: 'Close', exact: true }).click()
      await page
        .getByRole('dialog', { name: 'Leave the temporary password?' })
        .getByRole('button', { name: 'Cancel', exact: true })
        .click()
      await page.getByText('temporary-test-secret', { exact: true }).waitFor()
      page.once('dialog', (event) => event.dismiss())
      await page.evaluate(() => {
        location.hash = '#apis'
      })
      await page.waitForFunction((expected) => location.hash === expected, hash)
      await dialog.getByRole('button', { name: 'Close', exact: true }).click()
      await page
        .getByRole('dialog', { name: 'Leave the temporary password?' })
        .getByRole('button', { name: 'Continue', exact: true })
        .click()
      assert.equal(await page.getByText('temporary-test-secret', { exact: true }).count(), 0)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS temporary password protection for developers and operators')
}
