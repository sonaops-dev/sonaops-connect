import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split('\n')
    .map((line) => line.split('=')),
)
const user = JSON.parse(await readFile(process.argv[3], 'utf8'))
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1440, height: 1000 } })
const errors = []
page.on('pageerror', (error) => errors.push(error.message))
page.setDefaultTimeout(15_000)

try {
  await page.goto(settings.CONSOLE_ORIGIN)
  await page.getByLabel('Email', { exact: true }).fill(user.email)
  await page.getByLabel('Password', { exact: true }).fill(user.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.waitForURL(
    (url) => url.origin === settings.CONSOLE_ORIGIN && !url.pathname.startsWith('/auth/'),
  )
  await page.goto(settings.CONSOLE_ORIGIN + '/#webhook-delivery')
  await page.getByRole('button', { name: 'Add destination', exact: true }).click()
  const target = page.getByRole('dialog', { name: 'Add destination', exact: true })
  await target.getByLabel('Destination key', { exact: true }).fill('browser-restricted')
  await target
    .getByLabel('Destination HTTPS URL', { exact: true })
    .fill('https://restricted-webhook.fixture.test/browser')
  await target.getByRole('button', { name: 'Add destination', exact: true }).click()
  const credential = page.getByRole('dialog', { name: 'Webhook signing secret', exact: true })
  const secret = credential.getByLabel('Webhook signing secret', { exact: true })
  assert.equal(await secret.getAttribute('type'), 'password')
  const reveal = credential.getByRole('button', { name: 'Show signing secret', exact: true })
  await reveal.focus()
  await page.keyboard.press('Enter')
  assert.equal(await secret.getAttribute('type'), 'text')
  const hide = credential.getByRole('button', { name: 'Hide signing secret', exact: true })
  await hide.focus()
  await page.keyboard.press('Enter')
  assert.equal(await secret.getAttribute('type'), 'password')
  await page.evaluate(() => {
    window.testCopyWrites = []
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async (value) => window.testCopyWrites.push(value) },
    })
  })
  const copy = credential.getByRole('button', { name: 'Copy Webhook signing secret', exact: true })
  await copy.focus()
  await page.keyboard.press('Enter')
  await credential.getByRole('status').getByText('Copied.').waitFor()
  assert.equal(await page.evaluate(() => window.testCopyWrites.length), 1)
  assert.equal(
    await page.evaluate((value) => window.testCopyWrites[0] === value, await secret.inputValue()),
    true,
  )
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined })
    window.testManualCopies = []
    document.addEventListener('copy', (event) => {
      const input = document.activeElement
      if (!(input instanceof HTMLInputElement)) return
      window.testManualCopies.push(input.value.slice(input.selectionStart, input.selectionEnd))
      event.preventDefault()
    })
  })
  await copy.focus()
  await page.keyboard.press('Enter')
  await credential
    .getByRole('status')
    .getByText(
      'Copy unavailable. Show the signing secret, then focus the field below and use your copy shortcut.',
    )
    .waitFor()
  const manual = credential.getByLabel('Webhook signing secret for manual copying')
  await manual.waitFor()
  assert.equal(await manual.getAttribute('type'), 'password')
  await page.keyboard.press('Tab')
  assert.equal(await manual.evaluate((input) => document.activeElement === input), true)
  assert.equal(
    await manual.evaluate(
      (input) => input.selectionStart === 0 && input.selectionEnd === input.value.length,
    ),
    true,
  )
  await page.keyboard.press('ControlOrMeta+C')
  assert.equal(await page.evaluate(() => window.testManualCopies.length), 0)
  await reveal.focus()
  await page.keyboard.press('Enter')
  assert.equal(await manual.getAttribute('type'), 'text')
  await credential
    .getByRole('status')
    .getByText('Copy unavailable. Focus the field below and use your copy shortcut.')
    .waitFor()
  await manual.focus()
  await page.keyboard.press('ControlOrMeta+C')
  assert.equal(await page.evaluate(() => window.testManualCopies.length), 1)
  assert.equal(
    await page.evaluate((value) => window.testManualCopies[0] === value, await secret.inputValue()),
    true,
  )
  await credential.getByRole('button', { name: 'Close', exact: true }).click()
  await page
    .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    .getByRole('button', { name: 'Cancel', exact: true })
    .click()
  await secret.waitFor({ state: 'visible' })
  page.once('dialog', (dialog) => dialog.dismiss())
  await page.evaluate(() => {
    location.hash = '#overview'
  })
  await secret.waitFor({ state: 'visible' })
  assert.equal(
    await page.evaluate(() =>
      window.dispatchEvent(new Event('beforeunload', { cancelable: true })),
    ),
    false,
  )
  await credential.getByRole('button', { name: 'Close', exact: true }).click()
  await page
    .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    .getByRole('button', { name: 'Continue', exact: true })
    .click()
  await secret.waitFor({ state: 'detached' })

  const mutations = []
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      /\/(rotate|disable|replay)$/.test(new URL(request.url()).pathname)
    )
      mutations.push(new URL(request.url()).pathname)
  })
  const confirmAction = async (title, id, path) => {
    await page.getByRole('button', { name: title, exact: true }).click()
    let dialog = page.getByRole('dialog', { name: title, exact: true })
    await dialog.getByText(id, { exact: true }).waitFor()
    const previous = mutations.length
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(mutations.length, previous, 'Cancel must not submit the action')
    await page.getByRole('button', { name: title, exact: true }).click()
    dialog = page.getByRole('dialog', { name: title, exact: true })
    await dialog.getByText(id, { exact: true }).waitFor()
    const response = page.waitForResponse(
      (r) => new URL(r.url()).pathname === path && r.request().method() === 'POST',
    )
    await dialog.getByRole('button', { name: title, exact: true }).click()
    const result = await response
    assert.ok(result.ok(), `${title} failed with ${result.status()}`)
    assert.equal(mutations.length, previous + 1)
    return result
  }
  const prefix = '/manage/admin/webhook-delivery'
  const rotated = await confirmAction(
    'Rotate signing secret',
    'browser-restricted',
    prefix + '/targets/browser-restricted/rotate',
  )
  const rotatedData = await rotated.json()
  assert.equal(rotatedData.target.key, 'browser-restricted')
  assert.ok(rotatedData.secret.startsWith('whsec_'))
  const rotatedCredential = page.getByRole('dialog', {
    name: 'Webhook signing secret',
    exact: true,
  })
  await rotatedCredential.getByRole('button', { name: 'Close', exact: true }).click()
  await page
    .getByRole('dialog', { name: 'Leave the new secret?', exact: true })
    .getByRole('button', { name: 'Continue', exact: true })
    .click()

  await page.getByLabel('Event ID', { exact: true }).fill('browser-event')
  await page.getByLabel('Event JSON', { exact: true }).fill('{"fixture": true}')
  const queued = page.waitForResponse(
    (r) => new URL(r.url()).pathname === prefix + '/events' && r.request().method() === 'POST',
  )
  await page.getByRole('button', { name: 'Queue event', exact: true }).click()
  const delivery = (await (await queued).json()).deliveries[0]
  await page.getByRole('status').filter({ hasText: 'Event queued.' }).waitFor()
  const row = page.getByRole('row').filter({ hasText: /Pending|Sending|Failed/ })
  await row.getByRole('button', { name: 'Attempts', exact: true }).click()
  await page
    .getByRole('dialog', { name: 'Attempts', exact: true })
    .getByRole('button', { name: 'Close', exact: true })
    .click()

  let failed = false
  for (let tries = 0; tries < 30 && !failed; tries++) {
    const response = await page.request.get(
      settings.CONSOLE_ORIGIN + prefix + '/targets/browser-restricted/deliveries',
    )
    failed =
      response.ok() &&
      (await response.json()).some((item) => item.id === delivery.id && item.state === 'failed')
    if (!failed) await page.waitForTimeout(1000)
  }
  assert.ok(failed, 'Expected the restricted delivery to fail before replay')
  const refreshed = page.waitForResponse(
    (r) => new URL(r.url()).pathname === prefix + '/targets/browser-restricted/deliveries',
  )
  await page
    .locator('section')
    .filter({ has: page.getByRole('heading', { name: 'Delivery history', exact: true }) })
    .getByRole('button', { name: 'Refresh', exact: true })
    .click()
  assert.ok(
    (await (await refreshed).json()).some(
      (item) => item.id === delivery.id && item.state === 'failed',
    ),
  )
  await page.getByRole('button', { name: 'Replay delivery', exact: true }).waitFor()
  const replayed = await confirmAction(
    'Replay delivery',
    delivery.id,
    prefix + '/deliveries/' + delivery.id + '/replay',
  )
  assert.equal((await replayed.json()).replays, 1)
  await confirmAction(
    'Disable',
    'browser-restricted',
    prefix + '/targets/browser-restricted/disable',
  )
  const destinations = await (
    await page.request.get(settings.CONSOLE_ORIGIN + prefix + '/targets')
  ).json()
  assert.equal(destinations.find((item) => item.key === 'browser-restricted').enabled, false)
  assert.deepEqual(errors, [])
  console.log(
    'PASS D04 Chromium target creation, credential rotation, replay and disable confirmations',
  )
} finally {
  await browser.close()
}
