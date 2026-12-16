import assert from 'node:assert/strict'

export async function checkCatalogLinks(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US', viewport: { width: 1280, height: 800 } })
  const apis = [
    {
      id: 'api-one',
      name: 'First API',
      group_id: 'group',
      group: 'Orders',
      method: 'GET',
      path: '/api/first',
    },
    {
      id: 'api-two',
      name: 'Second API',
      group_id: 'group',
      group: 'Orders',
      method: 'POST',
      path: '/api/second',
    },
  ].map((api) => ({
    ...api,
    public_request: { format: 'none' },
    public_response: { mode: 'single', format: 'json', status: 200 },
    error_responses: [],
  }))
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json: route.request().url().endsWith('/session')
          ? { role: 'developer', email: 'developer@example.invalid' }
          : apis,
      }),
    )
    await page.goto(origin + '/#catalog?api=api-two')
    await page.getByRole('heading', { name: 'Second API', exact: true }).waitFor()
    await page.reload()
    await page.getByRole('heading', { name: 'Second API', exact: true }).waitFor()
    assert.equal(new URL(page.url()).hash, '#catalog?api=api-two')
    const search = page.getByLabel('Search APIs', { exact: true })
    await search.fill('First')
    await page.locator('.catalog-menu-item').getByText('First API').waitFor()
    assert.equal(await page.getByRole('heading', { name: 'Second API', exact: true }).count(), 1)
    assert.equal(new URL(page.url()).hash, '#catalog?api=api-two')
    await page.locator('.catalog-menu-item').getByText('First API').click()
    await page.getByRole('heading', { name: 'First API', exact: true }).waitFor()
    assert.equal(new URL(page.url()).hash, '#catalog?api=api-one')
    await page.goBack()
    await page.getByRole('heading', { name: 'Second API', exact: true }).waitFor()
    assert.equal(await search.inputValue(), '')
    await page.goForward()
    await page.getByRole('heading', { name: 'First API', exact: true }).waitFor()
    await search.fill('nothing matches')
    await page.getByText('No matching APIs', { exact: true }).waitFor()
    assert.equal(await page.getByRole('heading', { name: 'First API', exact: true }).count(), 1)
    await page.getByRole('button', { name: 'Clear search', exact: true }).click()
    await page.goto(origin + '/#catalog?api=not-available')
    await page.getByText('This API is unavailable', { exact: true }).waitFor()
    assert.equal(await page.getByRole('heading', { name: 'First API', exact: true }).count(), 0)
    await page.locator('.catalog-menu-item').getByText('Second API').click()
    await page.getByRole('heading', { name: 'Second API', exact: true }).waitFor()
    assert.equal(new URL(page.url()).hash, '#catalog?api=api-two')
    await page.getByRole('link', { name: 'API documentation', exact: true }).click()
    await page.waitForURL((url) => url.hash === '#catalog?api=api-one')
    await page.getByRole('heading', { name: 'First API', exact: true }).waitFor()
    console.log('PASS catalog deep links, browser history and search selection')
  } finally {
    await page.context().close()
  }
}
