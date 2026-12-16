import assert from 'node:assert/strict'

export async function checkValidationContrast(browser, origin) {
  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({ locale: 'en-US', viewport: { width: 320, height: 500 } })
    try {
      await page.addInitScript((value) => localStorage.setItem('sonaops-theme', value), theme)
      await page.route('**/manage/**', (route) =>
        route.fulfill({
          json: route.request().url().endsWith('/session')
            ? { role: 'admin', email: 'admin@example.test' }
            : [],
        }),
      )
      await page.goto(origin + '/#developers')
      await page.getByRole('button', { name: 'Create developer', exact: true }).first().click()
      const dialog = page.getByRole('dialog', { name: 'Create developer', exact: true })
      await dialog
        .getByRole('button', { name: 'Create and generate password', exact: true })
        .click()
      const alert = dialog.getByRole('alert').filter({ hasText: 'Enter a developer name.' })
      await alert.waitFor()
      const name = dialog.getByLabel('Name', { exact: true })
      assert.equal(await name.getAttribute('aria-invalid'), 'true')
      const errorID = await name.getAttribute('aria-describedby')
      assert.equal(await alert.getAttribute('id'), errorID)
      const ratio = await alert.evaluate((element) => {
        const parse = (value) => {
          const parts = value.match(/[\d.]+/g).map(Number)
          return [parts[0], parts[1], parts[2], parts[3] ?? 1]
        }
        const composite = (top, bottom) =>
          [0, 1, 2].map((index) => top[index] * top[3] + bottom[index] * (1 - top[3]))
        const foreground = parse(getComputedStyle(element).color)
        let background = [255, 255, 255]
        const layers = []
        for (let node = element; node; node = node.parentElement) {
          const color = parse(getComputedStyle(node).backgroundColor)
          if (color[3] > 0) layers.push(color)
          if (color[3] === 1) break
        }
        for (const color of layers.reverse()) background = composite(color, background)
        const rgb = composite(foreground, background)
        const luminance = (color) => {
          const linear = color.map((channel) => {
            const value = channel / 255
            return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
          })
          return linear[0] * 0.2126 + linear[1] * 0.7152 + linear[2] * 0.0722
        }
        const a = luminance(rgb),
          b = luminance(background)
        return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
      })
      assert.ok(ratio >= 4.5, `${theme} form error contrast ${ratio.toFixed(2)} is below 4.5`)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS validation error contrast and accessible association in both themes')
}
