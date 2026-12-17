import assert from 'node:assert/strict'

export async function checkRequestParameterAccess(browser, origin) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  try {
    await page.route('**/manage/**', (route) =>
      route.fulfill({
        json:
          new URL(route.request().url()).pathname === '/manage/session'
            ? { role: 'admin', email: 'admin@example.test' }
            : [],
      }),
    )
    await page.goto(origin + '/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page
      .getByRole('navigation', { name: 'API editor sections' })
      .getByText('Request configuration', { exact: true })
      .click()
    const request = page.locator('#api-request-public')
    const add = request.getByRole('button', { name: 'Add query parameter', exact: true })
    await add.click()
    await add.click()
    const names = request.getByLabel('Public request Query name', { exact: true })
    const first = names.nth(0)
    const second = names.nth(1)
    await first.fill('start')
    await first.blur()
    await second.fill('limit')
    await second.blur()
    await request
      .getByRole('checkbox', {
        name: 'Required: Public request, Query parameters, start',
        exact: true,
      })
      .waitFor({ state: 'attached' })
    const required = request.getByRole('checkbox', {
      name: 'Required: Public request, Query parameters, limit',
      exact: true,
    })
    await page.keyboard.press('Tab')
    await required.focus()
    const focusRing = async () =>
      required.locator('..').evaluate((element) => ({
        style: getComputedStyle(element).outlineStyle,
        color: getComputedStyle(element).outlineColor,
      }))
    assert.deepEqual(await focusRing(), { style: 'solid', color: 'rgb(0, 106, 112)' })
    await page.getByRole('button', { name: 'Switch to dark theme', exact: true }).click()
    await page.waitForFunction(() => document.body.getAttribute('arco-theme') === 'dark')
    await page.keyboard.press('Tab')
    await required.focus()
    assert.deepEqual(await focusRing(), { style: 'solid', color: 'rgb(157, 224, 216)' })
    await page.keyboard.press('Space')
    assert.equal(await required.isChecked(), true)
    assert.equal(
      await request
        .getByRole('checkbox', {
          name: 'Required: Public request, Query parameters, start',
          exact: true,
        })
        .isChecked(),
      false,
    )
    const remove = request.getByRole('button', {
      name: 'Remove parameter: Public request, Query parameters, limit',
      exact: true,
    })
    await remove.focus()
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Discard parameter settings?', exact: true })
    await dialog.waitFor()
    await dialog.getByRole('button', { name: 'Discard settings', exact: true }).click()
    assert.equal(
      await request
        .getByRole('button', {
          name: 'Remove parameter: Public request, Query parameters, limit',
          exact: true,
        })
        .count(),
      0,
    )
    assert.equal(
      await request
        .getByRole('button', {
          name: 'Remove parameter: Public request, Query parameters, start',
          exact: true,
        })
        .count(),
      1,
    )
    console.log(
      'PASS request parameter actions identify their target and support keyboard operations',
    )
  } finally {
    await page.context().close()
  }
}
