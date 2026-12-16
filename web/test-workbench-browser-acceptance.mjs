import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'

if (!process.argv[2]) throw new Error('Expected isolated acceptance settings.env')
const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
assert.equal(new URL(settings.CONSOLE_ORIGIN).hostname, '127.0.0.1')

// Exercise the console with controlled session permissions. Real authorization is
// covered separately by the management acceptance checks.
const browser = await chromium.launch({ channel: 'chromium' })
try {
  for (const allowed of [false, true]) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1360, height: 900 } })
    page.setDefaultTimeout(10_000)
    const errors = []
    page.on('pageerror', (error) => errors.push(error.message))
    let testCount = 0
    let releaseTest
    let notifyStarted
    const testStarted = new Promise((resolve) => {
      notifyStarted = resolve
    })
    const testPending = new Promise((resolve) => {
      releaseTest = resolve
    })
    let api = {
      id: '00000000-0000-4000-8000-000000000001',
      key: 'orders.get',
      name: 'Orders',
      group_id: '00000000-0000-4000-8000-000000000002',
      upstream_id: '00000000-0000-4000-8000-000000000003',
      group: 'Shop',
      upstream: 'Origin',
      method: 'GET',
      path: '/api/orders',
      upstream_method: 'GET',
      upstream_path: '/',
      public_request: { format: 'none' },
      upstream_request: { format: 'none' },
      bindings: [],
      public_response: { mode: 'single', format: 'json', status: 200 },
      outcome: { success_statuses: [200], errors: [] },
      revision: '00000000-0000-4000-8000-000000000004',
      enabled: true,
    }
    const scopes = ['apis:read', 'apis:write', ...(allowed ? ['apis:simulate'] : [])]
    const permissions = scopes.map((scope) => ({
      scope,
      resource_kind: 'api',
      resource_id: api.id,
    }))
    await page.route('**/manage/**', async (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      let data
      if (path === '/manage/session') {
        data = {
          id: '00000000-0000-4000-8000-000000000006',
          email: 'operator@example.invalid',
          role: 'operator',
          scopes,
          permissions,
        }
      } else if (path === '/manage/admin/apis' && request.method() === 'GET') {
        data = [api]
      } else if (path === `/manage/admin/apis/${api.id}` && request.method() === 'PUT') {
        api = {
          ...api,
          ...request.postDataJSON(),
          id: api.id,
          revision: '00000000-0000-4000-8000-000000000005',
        }
        data = api
      } else if (path === `/manage/admin/apis/${api.id}/test` && request.method() === 'POST') {
        assert.equal(request.postDataJSON().mode, 'simulate')
        testCount++
        if (testCount === 2) {
          notifyStarted()
          await testPending
        }
        data = { mode: 'simulate', request_id: 'test-request-1', response: { status: 200 } }
      } else {
        throw new Error(`Unexpected management request ${request.method()} ${path}`)
      }
      await route.fulfill({ json: data })
    })
    await page.goto(settings.CONSOLE_ORIGIN + '/#apis')
    await page.getByRole('button', { name: 'Edit', exact: true }).click()
    await page.getByText('Test and publish', { exact: true }).click()
    if (!allowed) {
      await page.getByText('You do not have permission to simulate or test this API.').waitFor()
      assert.equal(await page.getByRole('button', { name: 'Run simulation' }).count(), 0)
    } else {
      await page.getByText('Tests use the saved API configuration.').waitFor()
      const input = page.getByLabel('Public input (JSON)')
      const sample = '{"query":{"q":["value"]}}'
      await input.fill(sample)
      await page.getByRole('button', { name: 'Run simulation' }).click()
      await page.getByText('test-request-1').waitFor()
      await page.getByText('Endpoint', { exact: true }).first().click()
      await page.getByLabel('API Name').fill('Updated Orders')
      await page.getByText('Test and publish', { exact: true }).click()
      await page.getByText('Save the current configuration before testing.').waitFor()
      assert.equal(await input.isVisible(), false)
      await page.getByRole('button', { name: 'Save and test' }).click()
      await page
        .getByText('This result was produced using an earlier saved API configuration.', {
          exact: false,
        })
        .waitFor()
      assert.equal(await input.inputValue(), sample)
      await page.getByText('test-request-1').waitFor()
      await page.getByText('Endpoint', { exact: true }).first().click()
      await page.getByLabel('API Name').fill('Updated Orders again')
      await page.getByRole('button', { name: 'Save draft', exact: true }).click()
      await page.getByText('Test and publish', { exact: true }).click()
      assert.equal(await input.inputValue(), sample)
      await page.getByText('test-request-1').waitFor()
      assert.equal(
        await page.evaluate(() => {
          const e = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(e)
          return e.defaultPrevented
        }),
        true,
      )
      page.once('dialog', (prompt) => prompt.dismiss())
      await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
      assert.equal(await input.inputValue(), sample)
      page.once('dialog', (prompt) => prompt.accept())
      await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
      await page.getByRole('button', { name: 'Test API', exact: true }).click()
      const standalone = page.getByLabel('Public input (JSON)')
      await standalone.fill(sample)
      await page.getByRole('button', { name: 'Run simulation', exact: true }).click()
      await testStarted
      assert.equal(await page.getByRole('button', { name: 'Stop', exact: true }).count(), 0)
      await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
      assert.equal(await standalone.inputValue(), sample)
      await page.evaluate(() => {
        location.hash = '#overview'
      })
      await page.waitForURL('**/#apis')
      releaseTest()
      await page.getByText('test-request-1').waitFor()
      page.once('dialog', (prompt) => prompt.dismiss())
      await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
      assert.equal(await standalone.inputValue(), sample)
      page.once('dialog', (prompt) => prompt.accept())
      await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
      assert.equal(
        await page.evaluate(() => {
          const e = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(e)
          return e.defaultPrevented
        }),
        false,
      )
    }
    assert.deepEqual(errors, [])
    await page.close()
  }
  console.log(
    'PASS Chromium test workbench permissions, input retention and previous-result warning',
  )
} finally {
  await browser.close()
}
