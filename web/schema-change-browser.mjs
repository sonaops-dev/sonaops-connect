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
page.setDefaultTimeout(10000)
await page.route('**/manage/**', async (route) => {
  const path = new URL(route.request().url()).pathname
  if (path === '/manage/session')
    return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
  if (path === '/manage/admin/schemas')
    return route.fulfill({
      json: [
        {
          id: 'schema-id',
          key: 'shared',
          name: 'Shared example',
          generation: 1,
          definition: { type: 'string' },
        },
      ],
    })
  if (path === '/manage/admin/schemas/schema-id/versions')
    return route.fulfill({ json: [{ revision: 'sha256:example', definition: { type: 'string' } }] })
  throw new Error('Unexpected request ' + path)
})
async function choose(label, value) {
  await page.getByLabel(label, { exact: true }).click()
  await page
    .locator('.arco-select-option:visible')
    .filter({ hasText: new RegExp('^' + value + '$') })
    .last()
    .click()
}
try {
  await page.goto(origin + '/#schemas')
  await page.getByRole('button', { name: 'New shared schema', exact: true }).click()
  const drawer = page.getByRole('dialog', { name: 'Shared schema', exact: true })
  await choose('Schema definition type', 'string')
  assert.equal(await page.getByRole('dialog', { name: 'Change schema?', exact: true }).count(), 0)
  await choose('Schema definition type', 'object')
  assert.equal(await page.getByRole('dialog', { name: 'Change schema?', exact: true }).count(), 0)
  const root = drawer.getByRole('group', { name: 'Schema definition', exact: true })
  await choose('Schema definition type', 'string')
  const allowedValues = root.getByLabel('Allowed values (JSON array)', { exact: true })
  await allowedValues.fill('["unfinished"')
  await choose('Schema definition type', 'object')
  let confirm = page.getByRole('dialog', { name: 'Change schema?', exact: true })
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(await allowedValues.inputValue(), '["unfinished"')
  await allowedValues.fill('')
  await root.getByLabel('Min length', { exact: true }).fill('2')
  await root.getByLabel('Min length', { exact: true }).blur()
  await choose('Schema definition type', 'object')
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(await root.getByLabel('Min length', { exact: true }).inputValue(), '2')
  assert.match(
    await page.getByLabel('Schema definition type', { exact: true }).innerText(),
    /string/,
  )
  await choose('Schema definition type', 'object')
  await confirm.getByRole('button', { name: 'Change schema', exact: true }).click()
  await root.getByRole('button', { name: 'Add property', exact: true }).first().click()
  await root.getByLabel('Schema property name').first().fill('order')
  await root.getByLabel('Schema property name').first().blur()
  await choose('order type', 'object')
  const order = drawer.getByRole('group', { name: 'order', exact: true })
  await order.getByRole('button', { name: 'Add property', exact: true }).click()
  await order.getByLabel('Schema property name', { exact: true }).fill('sku')
  await order.getByLabel('Schema property name', { exact: true }).blur()
  await choose('order type', 'number')
  await confirm
    .getByText(
      'Changing the type of order removes its current fields, constraints and default value.',
      { exact: true },
    )
    .waitFor()
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.match(await page.getByLabel('order type', { exact: true }).innerText(), /object/)
  assert.equal(await order.getByLabel('Schema property name', { exact: true }).inputValue(), 'sku')
  await root.getByRole('button', { name: 'Use shared schema', exact: true }).first().click()
  confirm = page.getByRole('dialog', { name: 'Change schema?', exact: true })
  await confirm
    .getByText(
      'Using a shared schema for Schema definition removes its current inline definition, constraints and description.',
      { exact: true },
    )
    .waitFor()
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.equal(await order.getByLabel('Schema property name', { exact: true }).inputValue(), 'sku')
  await root.getByRole('button', { name: 'Use shared schema', exact: true }).first().click()
  await confirm.getByRole('button', { name: 'Change schema', exact: true }).click()
  await drawer.getByLabel('Shared schema', { exact: true }).click()
  await page.locator('.arco-select-option:visible').filter({ hasText: 'Shared example' }).click()
  await page.getByLabel('Pinned revision', { exact: true }).click()
  await page.locator('.arco-select-option:visible').filter({ hasText: 'sha256:example' }).click()
  await root.getByRole('button', { name: 'Use inline schema', exact: true }).click()
  await confirm
    .getByText(
      'Using an inline schema for Schema definition removes its selected shared schema and revision.',
      { exact: true },
    )
    .waitFor()
  await confirm.getByRole('button', { name: 'Cancel', exact: true }).click()
  assert.match(
    await page.getByLabel('Pinned revision', { exact: true }).innerText(),
    /sha256:example/,
  )
  await root.getByRole('button', { name: 'Use inline schema', exact: true }).click()
  await confirm.getByRole('button', { name: 'Change schema', exact: true }).click()
  assert.match(
    await page.getByLabel('Schema definition type', { exact: true }).innerText(),
    /string/,
  )
  console.log('PASS schema type and reference loss confirmation')
} finally {
  await browser.close()
}
