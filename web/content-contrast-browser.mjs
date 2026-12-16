import assert from 'node:assert/strict'

export async function checkContentContrast(browser, origin) {
  for (const theme of ['light', 'dark']) {
    const page = await browser.newPage({ locale: 'en-US' })
    try {
      await page.addInitScript((value) => localStorage.setItem('sonaops-theme', value), theme)
      await page.route('**/manage/**', (route) =>
        route.fulfill({
          json: route.request().url().endsWith('/session')
            ? { role: 'admin', email: 'admin@example.test' }
            : [],
        }),
      )
      const contrast = async (locator) =>
        locator.evaluate((element) => {
          const parse = (value) => {
            const parts = value.match(/[\d.]+/g).map(Number)
            return [parts[0], parts[1], parts[2], parts[3] ?? 1]
          }
          const composite = (top, bottom) =>
            [0, 1, 2].map((index) => top[index] * top[3] + bottom[index] * (1 - top[3]))
          const layers = []
          for (let node = element; node; node = node.parentElement) {
            const color = parse(getComputedStyle(node).backgroundColor)
            if (color[3]) layers.push(color)
            if (color[3] === 1) break
          }
          let background = [255, 255, 255]
          for (const layer of layers.reverse()) background = composite(layer, background)
          const foreground = composite(parse(getComputedStyle(element).color), background)
          const luminance = (color) => {
            const linear = color.map((channel) => {
              const value = channel / 255
              return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
            })
            return linear[0] * 0.2126 + linear[1] * 0.7152 + linear[2] * 0.0722
          }
          const a = luminance(foreground),
            b = luminance(background)
          return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
        })
      await page.goto(origin + '/#overview')
      for (const text of ['Last 24 hours', 'Configure and test the service connection.']) {
        const ratio = await contrast(page.getByText(text, { exact: true }))
        assert.ok(ratio >= 4.5, `${theme} ${text} contrast ${ratio.toFixed(2)}`)
      }
      const account = page.getByRole('button', { name: 'Account menu for admin@example.test' })
      assert.equal(await account.locator('.arco-avatar').getAttribute('aria-hidden'), 'true')
      assert.equal((await account.innerText()).trim(), 'admin@example.test')
      await page.goto(origin + '/#developers')
      const ratio = await contrast(page.getByText('No developers yet', { exact: true }))
      assert.ok(ratio >= 4.5, `${theme} empty-state title contrast ${ratio.toFixed(2)}`)
      await page.goto(origin + '/#apis')
      const link = page
        .getByRole('alert')
        .getByRole('link', { name: 'Register upstream', exact: true })
      assert.match(
        await link.evaluate((node) => getComputedStyle(node).textDecorationLine),
        /underline/,
      )
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS readable supporting text, empty states, links and account label in both themes')
}
