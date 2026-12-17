import assert from 'node:assert/strict'

export async function checkAPISelection(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  const apis = Array.from({ length: 12 }, (_, index) => ({
    id: `api-${index + 1}`,
    name: index < 2 ? 'Shared API' : `API ${String(index + 1).padStart(2, '0')}`,
    method: 'GET',
    path: `/api/${index + 1}`,
    group_id: 'group',
    upstream_id: 'upstream',
    public_request: { format: 'none' },
    public_response: { format: 'json' },
  }))
  let submitted
  try {
    await page.route('**/manage/**', (route) => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === '/manage/session')
        return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
      if (path === '/manage/admin/apis') return route.fulfill({ json: apis })
      if (path === '/manage/admin/publish/plan' && request.method() === 'POST') {
        submitted = request.postDataJSON()
        return route.fulfill({ status: 400, json: { message: 'Test review stopped' } })
      }
      return route.fulfill({ json: [] })
    })
    await page.goto(origin + '/#apis')
    const first = page.getByRole('checkbox', { name: 'Select Shared API (GET /api/1 · api-1)' })
    await page.getByRole('checkbox', { name: 'Select Shared API (GET /api/2 · api-2)' }).waitFor()
    await first.focus()
    await page.keyboard.press('Space')
    assert.equal(await first.isChecked(), true)
    const selectPage = page.getByRole('checkbox', { name: 'Select all APIs on this page' })
    assert.equal(await selectPage.evaluate((input) => input.indeterminate), true)
    await selectPage.focus()
    await page.keyboard.press('Space')
    await page.getByText('10 selected across pages and filters.', { exact: true }).waitFor()
    assert.equal(await selectPage.isChecked(), true)
    await page.getByRole('button', { name: 'Next page', exact: true }).focus()
    await page.keyboard.press('Enter')
    await page.getByText('Page 2 of 2 · 12 items', { exact: true }).waitFor()
    assert.equal(await selectPage.isChecked(), false)
    const eleventh = page.getByRole('checkbox', { name: 'Select API 11 (GET /api/11 · api-11)' })
    await eleventh.focus()
    await page.keyboard.press('Space')
    await page.getByText('11 selected across pages and filters.', { exact: true }).waitFor()
    assert.equal(await selectPage.evaluate((input) => input.indeterminate), true)
    const review = page.waitForResponse(
      (response) => new URL(response.url()).pathname === '/manage/admin/publish/plan',
    )
    await page.getByRole('button', { name: 'Publish selected APIs (11)', exact: true }).click()
    assert.equal((await review).status(), 400)
    assert.deepEqual(new Set(submitted.api_ids), new Set(apis.slice(0, 11).map((api) => api.id)))
    await page.getByLabel('Search API name, path, group or method').fill('API 11')
    assert.equal(await eleventh.isChecked(), true)
    await page.getByText('11 selected across pages and filters.', { exact: true }).waitFor()
    await page.getByRole('button', { name: 'Clear selection', exact: true }).click()
    assert.equal(await eleventh.isChecked(), false)
    assert.equal(await page.getByRole('button', { name: 'Publish selected APIs (11)' }).count(), 0)
    console.log(
      'PASS API selection is named, keyboard accessible and explicit across pages and filters',
    )
  } finally {
    await page.context().close()
  }
}
