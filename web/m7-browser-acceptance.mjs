import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
export async function checkM7(page) {
  const suffix = randomBytes(4).toString('hex'),
    key = 'browser-schema-' + suffix,
    name = 'Shared ' + suffix
  const send = async (path, method = 'GET', body) =>
    page.evaluate(
      async ({ path, method, body }) => {
        const response = await fetch('/manage/admin/' + path, {
          method,
          credentials: 'same-origin',
          headers: { 'Content-Type': 'application/json' },
          body: body === undefined ? undefined : JSON.stringify(body),
        })
        const payload = response.status === 204 ? null : await response.json()
        if (!response.ok)
          throw new Error(
            'M7 ' +
              method +
              ' ' +
              path +
              ' failed ' +
              response.status +
              ' ' +
              JSON.stringify(payload),
          )
        return payload
      },
      { path, method, body },
    )
  const click = async (name, root = page) => root.getByRole('button', { name, exact: true }).click()
  const choose = async (label, value) => {
    await page.locator('.arco-select[aria-label="' + label + '"]').click()
    await page.locator('.arco-select-option:visible').filter({ hasText: value }).first().click()
  }
  await page.getByRole('link', { name: 'Shared schemas', exact: true }).click()
  await click('New shared schema')
  let drawer = page.locator('.arco-drawer:visible')
  await drawer.getByLabel('Name', { exact: true }).fill(name)
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    true,
  )
  page.once('dialog', (dialog) => dialog.dismiss())
  await drawer.getByRole('button', { name: 'Close', exact: true }).click()
  assert.equal(await drawer.getByLabel('Name', { exact: true }).inputValue(), name)
  page.once('dialog', (dialog) => dialog.dismiss())
  await page.keyboard.press('Escape')
  assert.equal(await drawer.getByLabel('Name', { exact: true }).inputValue(), name)
  await drawer.getByLabel('Stable schema key', { exact: true }).fill(key)
  await click('Add property', drawer)
  const property = drawer.getByLabel('Schema property name', { exact: true })
  await property.fill('message')
  await property.blur()
  let saved = page.waitForResponse(
    (r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/manage/admin/schemas',
  )
  await click('Save draft', drawer)
  assert.equal((await saved).status(), 201)
  await page.getByRole('row').filter({ hasText: name }).waitFor()
  await page.waitForFunction(
    () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
  )
  assert.equal(
    await page.evaluate(() => {
      const event = new Event('beforeunload', { cancelable: true })
      window.dispatchEvent(event)
      return event.defaultPrevented
    }),
    false,
  )
  let entry = (await send('schemas')).find((x) => x.key === key)
  assert.ok(entry)
  const row = page.getByRole('row').filter({ hasText: name })
  saved = page.waitForResponse(
    (r) =>
      r.request().method() === 'POST' &&
      new URL(r.url()).pathname.endsWith('/schemas/' + entry.id + '/publish'),
  )
  await click(`Publish schema revision ${name} (${key})`, row)
  assert.ok((await saved).ok())
  const revisions = await send('schemas/' + entry.id + '/versions')
  assert.equal(revisions.length, 1)
  const revision = revisions[0].revision
  await click('New shared schema')
  drawer = page.locator('.arco-drawer:visible')
  const secondKey = 'browser-nested-' + suffix
  await drawer.getByLabel('Name', { exact: true }).fill('Nested ' + suffix)
  await drawer.getByLabel('Stable schema key', { exact: true }).fill(secondKey)
  await click('Use shared schema', drawer)
  await choose('Shared schema', name)
  await choose('Pinned revision', revision)
  await drawer.getByText('Resolved schema preview', { exact: true }).click()
  await drawer.locator('pre').filter({ hasText: 'message' }).waitFor()
  saved = page.waitForResponse(
    (r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/manage/admin/schemas',
  )
  await click('Save draft', drawer)
  assert.equal((await saved).status(), 201)
  const nested = (await send('schemas')).find((x) => x.key === secondKey)
  assert.deepEqual(nested.definition, { reference: { key, revision } })
  await click(
    `Publish schema revision Nested ${suffix} (${secondKey})`,
    page.getByRole('row').filter({ hasText: 'Nested ' + suffix }),
  )
  await page
    .getByRole('row')
    .filter({ hasText: 'Nested ' + suffix })
    .getByText('sha256:', { exact: false })
    .waitFor()
  const impact = await send('schemas/' + entry.id + '/impact')
  assert.ok(impact.schema_keys.includes(secondKey))
  // Register a draft HTTPS backend. Auth publication/calls are covered by the TLS fixture suite.
  const backend = await send('upstreams', 'POST', {
    name: 'Auth UI ' + suffix,
    identifier: 'auth-ui-' + suffix,
    address: 'https://auth-ui.example.invalid',
    description: 'UI credential isolation',
    allow_cidrs: [],
    timeout_ms: 0,
    health_path: '',
    breaker_failures: 0,
    breaker_cooldown_ms: 0,
    authentication: { type: 'none' },
    caller_identity: { type: 'none' },
  })
  await page.getByRole('link', { name: 'Upstreams', exact: true }).click()
  await click(
    `Manage Auth UI ${suffix} (auth-ui-${suffix})`,
    page.getByRole('row').filter({ hasText: 'Auth UI ' + suffix }),
  )
  await click('Authentication credentials')
  const dialog = page.getByRole('dialog', { name: 'Authentication credentials', exact: true })
  await dialog.getByLabel('Name', { exact: true }).fill('Basic ' + suffix)
  await click('Create credential profile', dialog)
  await dialog.getByLabel('username', { exact: true }).fill('test-user')
  const secret = 'test-only-' + randomBytes(12).toString('hex')
  await dialog.getByLabel('password', { exact: true }).fill(secret)
  saved = page.waitForResponse(
    (r) => r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/credentials'),
  )
  await click('Stage credential version', dialog)
  assert.equal((await saved).status(), 201)
  await dialog.getByText('Credential staged; secret input cleared.', { exact: true }).waitFor()
  assert.equal(await dialog.getByLabel('password', { exact: true }).inputValue(), '')
  let controls = 0
  const countControl = (request) => {
    if (
      request.method() === 'POST' &&
      /\/credentials\/[^/]+\/(activate|revoke)$/.test(new URL(request.url()).pathname)
    )
      controls++
  }
  page.on('request', countControl)
  await click('Activate credential', dialog)
  let confirmation = page.getByRole('dialog', { name: 'Activate credential', exact: true })
  await confirmation.getByText('Basic ' + suffix, { exact: false }).waitFor()
  await click('Cancel', confirmation)
  assert.equal(controls, 0)
  await click('Activate credential', dialog)
  await click('Activate credential', confirmation)
  await dialog.getByText('active', { exact: true }).waitFor()
  assert.equal(controls, 1)
  const profiles = await send('upstreams/' + backend.id + '/auth-profiles')
  const profile = profiles.find((x) => x.name === 'Basic ' + suffix)
  assert.ok(profile.active_credential_id)
  await click('Revoke credential', dialog)
  confirmation = page.getByRole('dialog', { name: 'Revoke credential', exact: true })
  await confirmation.getByText(profile.active_credential_id, { exact: true }).waitFor()
  await click('Cancel', confirmation)
  assert.equal(controls, 1)
  await click('Disable profile', dialog)
  confirmation = page.getByRole('dialog', { name: 'Disable profile', exact: true })
  await confirmation.getByText(profile.id, { exact: true }).waitFor()
  await click('Cancel', confirmation)
  assert.equal(
    (await send('upstreams/' + backend.id + '/auth-profiles')).find((x) => x.id === profile.id)
      .enabled,
    true,
  )
  page.off('request', countControl)
  assert.ok(!JSON.stringify(profiles).includes(secret))
  await click('Close', dialog)
  await click('Edit draft')
  drawer = page.locator('.arco-drawer:visible')
  await choose('Backend authentication', 'basic')
  await choose('Credential profile', 'Basic ' + suffix)
  saved = page.waitForResponse(
    (r) =>
      r.request().method() === 'PUT' &&
      new URL(r.url()).pathname.endsWith('/upstreams/' + backend.id),
  )
  await click('Save draft', drawer)
  assert.ok((await saved).ok())
  const upstream = (await send('upstreams')).find((x) => x.id === backend.id)
  assert.deepEqual(upstream.authentication, { type: 'basic', profile_id: profile.id })
  assert.equal(upstream.caller_identity.type, 'none')
  assert.ok(!JSON.stringify(upstream).includes(secret))
  console.log(
    'PASS M7 Chromium shared schema creation, immutable references, resolved preview, dependency impact, auth profiles, secret clearing and explicit backend authentication',
  )
}
