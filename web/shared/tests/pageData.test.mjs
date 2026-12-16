import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { createServer } from 'vite'

const require = createRequire(new URL('../package.json', import.meta.url))
const { createSSRApp, h } = require('vue')
const { renderToString } = require('vue/server-renderer')

test('latest refresh determines data and write readiness across failures and lost access', async () => {
  const vite = await createServer({
    configFile: false,
    server: { middlewareMode: true },
    appType: 'custom',
    logLevel: 'silent',
  })
  try {
    const { usePageData } = await vite.ssrLoadModule('/web/shared/src/pageData.ts')
    const { APIError } = await vite.ssrLoadModule('/web/shared/src/api.ts')
    const requests = []
    let state
    const app = createSSRApp({
      setup() {
        state = usePageData(
          () => new Promise((resolve, reject) => requests.push({ resolve, reject })),
          [],
        )
        return () => h('div')
      },
    })
    await renderToString(app)
    const first = state.refresh()
    const second = state.refresh()
    assert.equal(state.status.value, 'initial-loading')
    requests[1].resolve(['new'])
    await second
    assert.equal(state.status.value, 'ready')
    assert.deepEqual(state.data.value, ['new'])
    requests[0].reject(new APIError(403, 'Forbidden'))
    await first
    assert.equal(state.status.value, 'ready')
    assert.deepEqual(state.data.value, ['new'])
    const failed = state.refresh()
    assert.equal(state.status.value, 'refreshing')
    requests[2].reject(new APIError(503, 'Unavailable'))
    await failed
    assert.equal(state.status.value, 'stale')
    assert.deepEqual(state.data.value, ['new'])
    const retry = state.refresh()
    assert.equal(state.status.value, 'refreshing')
    assert.equal(state.error.value, '')
    requests[3].resolve([])
    await retry
    assert.equal(state.status.value, 'ready')
    assert.deepEqual(state.data.value, [])
    const forbidden = state.refresh()
    requests[4].reject(new APIError(403, 'Forbidden'))
    await forbidden
    assert.equal(state.status.value, 'forbidden')
    const afterForbidden = state.refresh()
    assert.equal(state.status.value, 'initial-loading')
    requests[5].reject(new APIError(503, 'Unavailable'))
    await afterForbidden
    assert.equal(state.status.value, 'initial-error')
  } finally {
    await vite.close()
  }
})
