import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const index = line.indexOf('=')
      return [line.slice(0, index), line.slice(index + 1)]
    }),
)
const origin = settings.CONSOLE_ORIGIN
if (new URL(origin).hostname !== '127.0.0.1') throw new Error('Expected loopback origin')
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US' })
const operator = {
  id: 'operator-id',
  email: 'operator@example.test',
  enabled: true,
  scopes: [],
  permissions: [],
  must_change_password: false,
}
const actions = []
await page.route('**/manage/**', async (route) => {
  const request = route.request()
  const path = new URL(request.url()).pathname
  if (path === '/manage/session')
    return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
  if (path === '/manage/admin/operator-accounts' && request.method() === 'GET')
    return route.fulfill({ json: [operator] })
  if (
    path === '/manage/admin/operator-accounts/operator-id/account' &&
    request.method() === 'POST'
  ) {
    const body = request.postDataJSON()
    actions.push(body)
    if (body.action === 'set_enabled') operator.enabled = body.enabled
    if (body.action === 'reset_password')
      return route.fulfill({
        json: {
          id: operator.id,
          email: operator.email,
          initial_password: 'example-temporary-secret',
          expires_at: '2030-01-01T00:00:00Z',
        },
      })
    return route.fulfill({ status: 204, body: '' })
  }
  return route.fulfill({ json: [] })
})
try {
  await page.goto(origin + '/#operators')
  const row = page.getByRole('row').filter({ hasText: operator.email })
  for (const [label, action] of [
    ['Reset password', 'reset_password'],
    ['Revoke sessions', 'revoke_sessions'],
    ['Disable', 'set_enabled'],
    ['Enable', 'set_enabled'],
  ]) {
    const count = actions.length
    await row.getByRole('button', { name: `${label} for ${operator.email}`, exact: true }).click()
    const confirm = page.getByRole('dialog', { name: label, exact: true })
    await confirm.getByText(operator.email, { exact: true }).waitFor()
    await confirm.getByText('End all active sessions for this account.', { exact: true }).waitFor()
    await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(actions.length, count)
    await row.getByRole('button', { name: `${label} for ${operator.email}`, exact: true }).click()
    await confirm.getByRole('button', { name: label, exact: true }).click()
    await confirm.waitFor({ state: 'hidden' })
    assert.equal(actions.length, count + 1)
    assert.equal(actions.at(-1).action, action)
    if (action === 'set_enabled') assert.equal(actions.at(-1).enabled, label === 'Enable')
    if (action === 'reset_password') {
      const issued = page.getByRole('dialog', { name: 'Initial operator credentials', exact: true })
      await issued.getByText('example-temporary-secret', { exact: true }).waitFor()
      await issued.getByRole('button', { name: 'Close', exact: true }).click()
      await page
        .getByRole('dialog', { name: 'Leave the temporary password?' })
        .getByRole('button', { name: 'Continue', exact: true })
        .click()
    }
  }
  console.log('PASS operator account action confirmation and cancellation')
} finally {
  await browser.close()
}
