import assert from 'node:assert/strict'

export async function checkBundleDrafts(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', acceptDownloads: true })
  page.setDefaultTimeout(10000)
  let planned = false
  const plan = {
    id: 'plan-1',
    name: 'Example',
    revision: 'revision-1',
    status: 'planned',
    base_version_id: 1,
    expires_at: '2030-01-01T00:00:00Z',
    changes: [],
    candidates: [
      { api_id: 'api1', name: 'Example API', definition: { public_response: { format: 'json' } } },
    ],
  }
  try {
    await page.route('**/manage/**', async (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      let data = []
      if (path === '/manage/session')
        data = { id: 'admin', role: 'admin', email: 'admin@example.test' }
      else if (path === '/manage/admin/versions')
        data = [
          { id: 1, active: true },
          { id: 2, active: false },
        ]
      else if (path === '/manage/admin/versions/1/apis' || path === '/manage/admin/versions/2/apis')
        data = [{ key: 'example', name: 'Example API', method: 'GET', path: '/api/example' }]
      else if (path === '/manage/admin/change-sets') data = planned ? [plan] : []
      else if (path === '/manage/admin/bundles/plan') {
        planned = true
        data = plan
      } else if (path === '/manage/admin/change-sets/plan-1/test')
        data = { passed: true, actual: {} }
      else if (path === '/manage/admin/change-sets/plan-1/review') data = { revision: 'review-1' }
      else if (path === '/manage/admin/change-sets/plan-1/publish') data = { id: 3 }
      else if (path === '/manage/admin/bundles/export') data = { name: 'exported', apis: [] }
      return route.fulfill({ json: data })
    })
    const protectUnload = async () =>
      assert.equal(
        await page.evaluate(() => {
          const e = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(e)
          return e.defaultPrevented
        }),
        true,
      )
    const withoutUnload = async () =>
      assert.equal(
        await page.evaluate(() => {
          const e = new Event('beforeunload', { cancelable: true })
          window.dispatchEvent(e)
          return e.defaultPrevented
        }),
        false,
      )
    await page.goto(origin + '/#bundles')
    const upload = page.locator('input[type=file]')
    await upload.setInputFiles({
      name: 'example.json',
      mimeType: 'application/json',
      buffer: Buffer.from(JSON.stringify({ name: 'Example', apis: [] })),
    })
    await page.getByText('example.json', { exact: true }).waitFor()
    await protectUnload()
    page.once('dialog', (event) => event.dismiss())
    await page.evaluate(() => {
      location.hash = '#apis'
    })
    await page.waitForFunction(() => location.hash === '#bundles')
    page.once('dialog', (event) => event.dismiss())
    await upload.setInputFiles({
      name: 'replacement.json',
      mimeType: 'application/json',
      buffer: Buffer.from('{"apis":[]}'),
    })
    assert.equal(await upload.evaluate((input) => input.files[0]?.name), 'example.json')
    await page.getByRole('button', { name: 'Preview import', exact: true }).click()
    let review = page.getByRole('dialog', { name: 'Review Example', exact: true })
    await review.waitFor()
    await review.getByRole('button', { name: 'Close', exact: true }).click()
    await withoutUnload()
    await page.getByRole('button', { name: 'Review', exact: true }).click()
    review = page.getByRole('dialog', { name: 'Review Example', exact: true })
    const sample = review.getByLabel('Asserted test case for Example API')
    await sample.fill('{"input":{}}')
    await protectUnload()
    page.once('dialog', (event) => event.dismiss())
    await review.getByRole('button', { name: 'Close', exact: true }).click()
    assert.equal(await sample.inputValue(), '{"input":{}}')
    await review.getByRole('button', { name: 'Run candidate test' }).click()
    await review.getByText('Recorded test passed', { exact: true }).waitFor()
    await review.getByRole('button', { name: 'Review tested changes' }).click()
    await review.getByRole('button', { name: 'Publish changes' }).click()
    await review.waitFor({ state: 'detached' })
    await withoutUnload()
    await page.getByRole('button', { name: 'Export APIs' }).click()
    let exp = page.getByRole('dialog', { name: 'Export published APIs' })
    await exp.getByLabel('Bundle name').fill('example')
    await exp
      .getByRole('checkbox', { name: /Example API/ })
      .locator('..')
      .click()
    await protectUnload()
    await exp.getByLabel('Source release').click()
    page.once('dialog', (event) => event.dismiss())
    await page.locator('.arco-select-option:visible').filter({ hasText: '#2' }).click()
    assert.match(await exp.getByLabel('Source release').innerText(), /#1/)
    assert.equal(await exp.getByRole('checkbox', { name: /Example API/ }).isChecked(), true)
    page.once('dialog', (event) => event.dismiss())
    await exp.getByRole('button', { name: 'Cancel', exact: true }).click()
    assert.equal(await exp.getByLabel('Bundle name').inputValue(), 'example')
    const download = page.waitForEvent('download')
    await exp.getByRole('button', { name: 'Download bundle' }).click()
    await download
    await exp.waitFor({ state: 'detached' })
    await withoutUnload()
    console.log('PASS bundle import, review and export draft protection')
  } finally {
    await page.context().close()
  }
}
