import assert from 'node:assert/strict'

export async function checkUpstreamCredentialTransitions(browser, origin) {
  for (const scenario of ['activate', 'discard', 'external', 'refresh-failure']) {
    const page = await browser.newPage({ locale: 'en-US' })
    page.setDefaultTimeout(10000)
    let upstream = {
      id: 'up1',
      identifier: 'origin',
      name: 'Origin',
      host: 'example.test',
      port: 443,
      scheme: 'https',
      enabled: true,
      published: false,
      published_config: null,
      caller_identity: { type: 'signed_jwt' },
      authentication: { type: 'none' },
      referenced_apis: [],
      has_active_credential: true,
      active_credential_id: 'old-key',
      pending_credential_id: 'staged-key',
      allow_cidrs: [],
    }
    let failRefresh = false
    let writes = 0
    try {
      await page.route('**/manage/**', (route) => {
        const req = route.request(),
          path = new URL(req.url()).pathname
        if (path === '/manage/session')
          return route.fulfill({ json: { role: 'admin', email: 'admin@example.test' } })
        if (path === '/manage/admin/upstreams')
          return failRefresh
            ? route.fulfill({ status: 503, json: { message: 'Unavailable' } })
            : route.fulfill({ json: [upstream] })
        if (path.endsWith('/gateway-status'))
          return route.fulfill({ json: { instance_id: 'gateway', release_id: 0, generation: 0 } })
        if (
          path.endsWith('/credentials/staged-key/activate') ||
          path.endsWith('/credentials/staged-key/discard')
        ) {
          writes++
          const next = { ...upstream }
          delete next.pending_credential_id
          if (scenario !== 'discard') next.active_credential_id = 'staged-key'
          if (scenario === 'external') next.name = 'Changed elsewhere'
          upstream = next
          if (scenario === 'refresh-failure') failRefresh = true
          return route.fulfill({ status: 204 })
        }
        return route.fulfill({ json: [] })
      })
      await page.goto(origin + '/#upstreams')
      await page.getByRole('button', { name: 'Manage', exact: true }).click()
      await page.getByRole('button', { name: 'Signing credentials', exact: true }).click()
      const modal = page.getByRole('dialog', { name: 'Signing credentials', exact: true })
      const discard = scenario === 'discard'
      await modal
        .getByRole('button', { name: discard ? 'Discard staged key' : 'Activate key', exact: true })
        .click()
      const confirmation = page.getByRole('dialog', {
        name: discard ? 'Discard staged signing key' : 'Activate signing key',
        exact: true,
      })
      await confirmation
        .getByRole('button', {
          name: discard ? 'Confirm discard' : 'Confirm activation',
          exact: true,
        })
        .click()
      await confirmation.waitFor({ state: 'hidden' })
      const generate = modal.getByRole('button', { name: 'Generate signing key', exact: true })
      if (scenario === 'activate' || scenario === 'discard') {
        await page.waitForFunction(() =>
          Array.from(document.querySelectorAll('button')).some(
            (button) => button.textContent?.trim() === 'Generate signing key' && !button.disabled,
          ),
        )
        assert.equal(await generate.isDisabled(), false)
      } else {
        await modal.getByText(/Data is updating or may be out of date/).waitFor()
        await page.waitForFunction(
          () => !document.querySelector('button[aria-label="Refresh"]')?.disabled,
        )
        const action =
          scenario === 'refresh-failure'
            ? modal.getByRole('button', { name: 'Activate key', exact: true })
            : generate
        assert.equal(await action.isDisabled(), true)
      }
      assert.equal(writes, 1)
    } finally {
      await page.context().close()
    }
  }
  console.log('PASS signing key transitions accept only verified own changes')
}
