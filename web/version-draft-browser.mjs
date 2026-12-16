import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
const origin = settings.CONSOLE_ORIGIN
if (new URL(origin).hostname !== '127.0.0.1') throw new Error('Expected isolated loopback origin')
const browser = await chromium.launch({ channel: 'chromium' })
const page = await browser.newPage({ locale: 'en-US' })
const api = {
  id: 'api-1',
  name: 'Orders',
  method: 'GET',
  path: '/api/orders',
  group_id: '',
  upstream_id: '',
  public_response: { format: 'json' },
}
const plan = {
  id: 'plan-1',
  revision: 'revision',
  active_version: 0,
  added: [],
  changed: [],
  removed: [],
  effective_governance: {},
  candidates: [{ api_id: api.id, name: api.name, definition: api }],
}
let releaseTest
const pendingTest = new Promise((resolve) => {
  releaseTest = resolve
})
let groupSaves = 0
await page.route('**/manage/**', async (route) => {
  const req = route.request()
  const path = new URL(req.url()).pathname
  let data
  let status = 200
  if (path === '/manage/session') data = { role: 'admin', email: 'admin@example.test' }
  else if (path === '/manage/admin/groups' && req.method() === 'GET') data = []
  else if (path === '/manage/admin/groups' && req.method() === 'POST') {
    groupSaves++
    status = 201
    data = {}
  } else if (path === '/manage/admin/versions') data = []
  else if (path === '/manage/admin/apis') data = [api]
  else if (path === '/manage/admin/publish/plan') data = plan
  else if (path === '/manage/admin/change-sets/plan-1/test') {
    await pendingTest
    data = { passed: true }
  } else if (path === '/manage/admin/change-sets/plan-1/review') data = { revision: 'reviewed' }
  else if (path === '/manage/admin/change-sets/plan-1/publish') data = {}
  else throw new Error(`Unexpected request ${req.method()} ${path}`)
  await route.fulfill({ status, json: data })
})
function unloadBlocked() {
  return page.evaluate(() => {
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    return event.defaultPrevented
  })
}
try {
  await page.goto(origin + '/#groups')
  await page.getByRole('button', { name: 'New group', exact: true }).click()
  let dialog = page.getByRole('dialog', { name: 'New API group', exact: true })
  await dialog.getByPlaceholder('e.g. Order management', { exact: true }).fill('New group')
  assert.equal(await unloadBlocked(), true)
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(
    await dialog.getByPlaceholder('e.g. Order management', { exact: true }).inputValue(),
    'New group',
  )
  await dialog.getByPlaceholder('orders', { exact: true }).fill('new-group')
  await dialog.getByRole('button', { name: 'Save', exact: true }).click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(groupSaves, 1)
  assert.equal(await unloadBlocked(), false)
  await page.goto(origin + '/#versions')
  await page.getByRole('button', { name: 'Publish release', exact: true }).click()
  dialog = page.getByRole('dialog', { name: 'Publish a release', exact: true })
  await dialog
    .getByRole('checkbox', { name: /^Orders / })
    .locator('..')
    .click()
  await dialog.getByRole('button', { name: 'Preview changes', exact: true }).click()
  const sample = dialog.getByLabel('Asserted test case for Orders', { exact: true })
  await sample.fill('{"input":{}}')
  await dialog.getByLabel('Notes', { exact: true }).fill('Review note')
  assert.equal(await unloadBlocked(), true)
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Close', exact: true }).click()
  assert.equal(await sample.inputValue(), '{"input":{}}')
  page.once('dialog', (prompt) => prompt.dismiss())
  await dialog.getByRole('button', { name: 'Change API selection', exact: true }).click()
  assert.equal(await sample.inputValue(), '{"input":{}}')
  await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).click()
  assert.equal(await dialog.getByRole('button', { name: 'Close', exact: true }).isDisabled(), true)
  await page.evaluate(() => {
    location.hash = '#overview'
  })
  await page.waitForURL('**/#versions')
  assert.equal(await dialog.isVisible(), true)
  assert.equal(await unloadBlocked(), true)
  releaseTest()
  await dialog.getByText('Recorded test passed', { exact: true }).waitFor()
  page.once('dialog', (prompt) => prompt.accept())
  await dialog.getByRole('button', { name: 'Change API selection', exact: true }).click()
  assert.equal(await dialog.getByRole('checkbox', { name: /^Orders / }).isChecked(), true)
  assert.equal(await dialog.getByLabel('Notes', { exact: true }).inputValue(), 'Review note')
  await dialog.getByRole('button', { name: 'Preview changes', exact: true }).click()
  await dialog.getByLabel('Asserted test case for Orders', { exact: true }).fill('{"input":{}}')
  await dialog.getByRole('button', { name: 'Run candidate test', exact: true }).click()
  await dialog.getByText('Recorded test passed', { exact: true }).waitFor()
  await dialog.getByRole('button', { name: 'Review tested changes', exact: true }).click()
  await dialog.getByRole('button', { name: 'Publish release', exact: true }).click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(await unloadBlocked(), false)
  console.log('PASS API group and release review draft guards')
} finally {
  releaseTest()
  await browser.close()
}
