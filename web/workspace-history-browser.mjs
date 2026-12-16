import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { chromium } from 'playwright'
import ts from 'typescript'

const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
const origin = settings.CONSOLE_ORIGIN
if (new URL(origin).hostname !== '127.0.0.1') throw new Error('Expected isolated loopback origin')
const browser = await chromium.launch({ channel: 'chromium' })
async function setup({
  legacy = false,
  unknown = false,
  forceNoncancelable = false,
  failRestore = false,
  delayedRestore = false,
  primitiveState = false,
} = {}) {
  const page = await browser.newPage({ locale: 'en-US' })
  page.setDefaultTimeout(10000)
  if (legacy || unknown || forceNoncancelable)
    await page.addInitScript(
      ({ legacy, unknown, forceNoncancelable, failRestore, delayedRestore, primitiveState }) => {
        if (legacy) {
          Object.defineProperty(window, 'navigation', { value: undefined, configurable: true })
          Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true })
        }
        if (forceNoncancelable) {
          const native = window.navigation
          const listeners = new Map()
          Object.defineProperty(window, 'navigation', {
            configurable: true,
            value: {
              get currentEntry() {
                return native.currentEntry
              },
              addEventListener(type, listener) {
                const wrap = (event) =>
                  listener({
                    hashChange: event.hashChange,
                    navigationType: event.navigationType,
                    destination: event.destination,
                    cancelable: event.navigationType === 'traverse' ? false : event.cancelable,
                    preventDefault: () => event.preventDefault(),
                  })
                listeners.set(listener, wrap)
                native.addEventListener(type, wrap)
              },
              removeEventListener(type, listener) {
                native.removeEventListener(type, listeners.get(listener))
              },
              traverseTo(key) {
                if (delayedRestore) {
                  return {
                    finished: new Promise((resolve, reject) => {
                      window.releaseHistoryRestore = () =>
                        native.traverseTo(key).finished.then(resolve, reject)
                    }),
                  }
                }
                return failRestore
                  ? { finished: Promise.reject(new Error('simulated restore failure')) }
                  : native.traverseTo(key)
              },
            },
          })
        }
        if (unknown && !sessionStorage.getItem('history-test-initialized')) {
          sessionStorage.setItem('history-test-initialized', '1')
          history.replaceState(primitiveState ? 'original' : { foreign: 'original' }, '', '#apis')
          history.pushState(primitiveState ? 'current' : { foreign: 'current' }, '', '#groups')
        }
      },
      { legacy, unknown, forceNoncancelable, failRestore, delayedRestore, primitiveState },
    )
  await page.route('**/manage/**', (route) =>
    route.fulfill({
      json: route.request().url().endsWith('/session')
        ? { role: 'admin', email: 'admin@example.test' }
        : [],
    }),
  )
  await page.goto(origin + '/#overview')
  return page
}
async function tick(page) {
  await page.waitForTimeout(180)
}
async function draftGroup(page) {
  await page.getByRole('button', { name: 'New group', exact: true }).click()
  await page.getByPlaceholder('e.g. Order management', { exact: true }).fill('Unsaved group')
}
async function attempt(page, direction, expected) {
  const prompted = new Promise((resolve, reject) =>
    page.once('dialog', (dialog) => dialog.dismiss().then(resolve, reject)),
  )
  const traversal = (
    direction === 'back' ? page.goBack({ timeout: 1200 }) : page.goForward({ timeout: 1200 })
  ).catch(() => {})
  await prompted
  await traversal
  await tick(page)
  assert.equal(new URL(page.url()).hash, expected)
}
async function closeGroup(page) {
  const handled = new Promise((resolve, reject) =>
    page.once('dialog', (dialog) => dialog.accept().then(resolve, reject)),
  )
  await page
    .getByRole('dialog', { name: 'New API group', exact: true })
    .getByRole('button', { name: 'Cancel', exact: true })
    .click()
  await handled
}
try {
  for (const legacy of [false, true]) {
    const page = await setup({ legacy })
    await page.getByRole('link', { name: 'APIs', exact: true }).click()
    await page.getByRole('link', { name: 'API groups', exact: true }).click()
    await draftGroup(page)
    const multiRejected = new Promise((resolve, reject) =>
      page.once('dialog', (dialog) => dialog.dismiss().then(resolve, reject)),
    )
    await page.evaluate(() => history.go(-2))
    await multiRejected
    await tick(page)
    assert.equal(new URL(page.url()).hash, '#groups')
    await attempt(page, 'back', '#groups')
    await attempt(page, 'back', '#groups')
    assert.equal(await page.getByPlaceholder('e.g. Order management').inputValue(), 'Unsaved group')
    await closeGroup(page)
    await page.evaluate(() => history.back())
    await page.waitForURL('**/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page.getByLabel('API Name', { exact: true }).fill('Unsaved API')
    await attempt(page, 'forward', '#apis')
    await attempt(page, 'forward', '#apis')
    assert.equal(await page.getByLabel('API Name', { exact: true }).inputValue(), 'Unsaved API')
    const handled = new Promise((resolve, reject) =>
      page.once('dialog', (dialog) => dialog.accept().then(resolve, reject)),
    )
    await page.getByRole('button', { name: 'Back to APIs', exact: true }).click()
    await handled
    await page.evaluate(() => history.forward())
    await page.waitForURL('**/#groups')
    await page.reload()
    await page.getByRole('button', { name: 'New group', exact: true }).waitFor()
    await page.evaluate(() => history.back())
    await page.waitForURL('**/#apis')
    await page.getByRole('button', { name: 'New API', exact: true }).click()
    await page.getByLabel('API Name', { exact: true }).fill('Another draft')
    let count = 0
    const accepted = new Promise((resolve, reject) =>
      page.once('dialog', (dialog) => {
        count++
        dialog.accept().then(resolve, reject)
      }),
    )
    await page.getByRole('link', { name: 'API groups', exact: true }).click()
    await accepted
    await page.waitForURL('**/#groups')
    assert.equal(count, 1)
    await page.context().close()
  }
  // History created by another script before the application mounts is left intact.
  const external = await setup({ unknown: true })
  await draftGroup(external)
  await attempt(external, 'back', '#groups')
  await closeGroup(external)
  await external.evaluate(() => history.back())
  await external.waitForURL('**/#apis')
  assert.equal(await external.evaluate(() => history.state.foreign), 'original')
  await external.getByRole('button', { name: 'New API', exact: true }).click()
  await external.getByLabel('API Name', { exact: true }).fill('External history draft')
  const directRejected = new Promise((resolve, reject) =>
    external.once('dialog', (dialog) => dialog.dismiss().then(resolve, reject)),
  )
  const directHash = external.evaluate(() => {
    location.hash = '#groups'
  })
  await directRejected
  await directHash
  assert.equal(new URL(external.url()).hash, '#apis')
  await attempt(external, 'forward', '#apis')
  const closeExternal = new Promise((resolve, reject) =>
    external.once('dialog', (dialog) => dialog.accept().then(resolve, reject)),
  )
  await external.getByRole('button', { name: 'Back to APIs', exact: true }).click()
  await closeExternal
  await external.goForward({ timeout: 5000 })
  await external.waitForURL('**/#groups')
  assert.equal(await external.evaluate(() => history.state.foreign), 'current')
  await external.context().close()

  // Force a non-cancelable traversal to exercise key-based compensation.
  const forced = await setup({ unknown: true, forceNoncancelable: true })
  await draftGroup(forced)
  await attempt(forced, 'back', '#groups')
  await closeGroup(forced)
  await forced.evaluate(() => history.back())
  await forced.waitForURL('**/#apis')
  assert.equal(await forced.evaluate(() => history.state.foreign), 'original')
  await forced.context().close()

  // A pending compensation must not be replaced by a new in-app navigation.
  const delayed = await setup({ unknown: true, forceNoncancelable: true, delayedRestore: true })
  await draftGroup(delayed)
  const rejected = new Promise((resolve, reject) =>
    delayed.once('dialog', (dialog) => dialog.dismiss().then(resolve, reject)),
  )
  await delayed.evaluate(() => history.back())
  await rejected
  await delayed.waitForFunction(() => typeof window.releaseHistoryRestore === 'function')
  assert.equal(new URL(delayed.url()).hash, '#apis')
  await delayed.locator('a[href="#versions"]').evaluate((link) => link.click())
  assert.equal(new URL(delayed.url()).hash, '#apis')
  assert.equal(
    await delayed.getByPlaceholder('e.g. Order management').inputValue(),
    'Unsaved group',
  )
  await delayed.evaluate(() => window.releaseHistoryRestore())
  await delayed.waitForURL('**/#groups')
  await closeGroup(delayed)
  await delayed.context().close()

  // If browser compensation fails, restore the address and warn about history.
  const failedRestore = await setup({ unknown: true, forceNoncancelable: true, failRestore: true })
  await draftGroup(failedRestore)
  const failureNotices = []
  const failureHandled = new Promise((resolve, reject) => {
    failedRestore.on('dialog', async function listener(dialog) {
      try {
        failureNotices.push(dialog.type())
        if (dialog.type() === 'confirm') await dialog.dismiss()
        else {
          await dialog.accept()
          failedRestore.off('dialog', listener)
          resolve()
        }
      } catch (error) {
        reject(error)
      }
    })
  })
  await failedRestore.evaluate(() => history.back())
  await failureHandled
  assert.deepEqual(failureNotices, ['confirm', 'alert'])
  assert.equal(new URL(failedRestore.url()).hash, '#groups')
  assert.equal(await failedRestore.evaluate(() => history.state.foreign), 'current')
  assert.equal(
    await failedRestore.getByPlaceholder('e.g. Order management').inputValue(),
    'Unsaved group',
  )
  await closeGroup(failedRestore)
  await failedRestore.evaluate(() => history.back())
  await failedRestore.waitForURL('**/#apis')
  assert.equal(await failedRestore.evaluate(() => history.state.foreign), 'original')
  await failedRestore.context().close()

  // The History-only API cannot infer the direction of an unmarked entry. The
  // fallback retains the target and explicitly reports possible forward loss.
  const legacyExternal = await setup({ legacy: true, unknown: true })
  await draftGroup(legacyExternal)
  const notices = []
  const handled = new Promise((resolve, reject) => {
    legacyExternal.on('dialog', async function listener(dialog) {
      try {
        notices.push(dialog.type())
        if (dialog.type() === 'confirm') await dialog.dismiss()
        else {
          await dialog.accept()
          legacyExternal.off('dialog', listener)
          resolve()
        }
      } catch (error) {
        reject(error)
      }
    })
  })
  await legacyExternal.evaluate(() => history.back())
  await handled
  assert.deepEqual(notices, ['confirm', 'alert'])
  assert.equal(new URL(legacyExternal.url()).hash, '#groups')
  assert.equal(await legacyExternal.evaluate(() => history.state.foreign), 'current')
  await closeGroup(legacyExternal)
  await legacyExternal.evaluate(() => history.back())
  await legacyExternal.waitForURL('**/#apis')
  assert.equal(await legacyExternal.evaluate(() => history.state.foreign), 'original')
  await legacyExternal.getByRole('button', { name: 'New API', exact: true }).click()
  await legacyExternal.getByLabel('API Name', { exact: true }).fill('Forward draft')
  const forwardNotices = []
  const forwardHandled = new Promise((resolve, reject) => {
    legacyExternal.on('dialog', async function listener(dialog) {
      try {
        forwardNotices.push(dialog.type())
        if (dialog.type() === 'confirm') await dialog.dismiss()
        else {
          await dialog.accept()
          legacyExternal.off('dialog', listener)
          resolve()
        }
      } catch (error) {
        reject(error)
      }
    })
  })
  await legacyExternal.evaluate(() => history.forward())
  await forwardHandled
  assert.deepEqual(forwardNotices, ['confirm', 'alert'])
  assert.equal(new URL(legacyExternal.url()).hash, '#apis')
  assert.equal(
    await legacyExternal.getByLabel('API Name', { exact: true }).inputValue(),
    'Forward draft',
  )
  const closeLegacy = new Promise((resolve, reject) =>
    legacyExternal.once('dialog', (dialog) => dialog.accept().then(resolve, reject)),
  )
  await legacyExternal.getByRole('button', { name: 'Back to APIs', exact: true }).click()
  await closeLegacy
  await legacyExternal.goBack({ timeout: 5000 })
  await legacyExternal.waitForURL('**/#groups')
  await legacyExternal.context().close()

  const primitive = await setup({ legacy: true, unknown: true, primitiveState: true })
  await draftGroup(primitive)
  const primitiveNotices = []
  const primitiveHandled = new Promise((resolve, reject) => {
    primitive.on('dialog', async function listener(dialog) {
      try {
        primitiveNotices.push(dialog.type())
        if (dialog.type() === 'confirm') await dialog.dismiss()
        else {
          await dialog.accept()
          primitive.off('dialog', listener)
          resolve()
        }
      } catch (error) {
        reject(error)
      }
    })
  })
  await primitive.evaluate(() => history.back())
  await primitiveHandled
  assert.deepEqual(primitiveNotices, ['confirm', 'alert'])
  assert.equal(new URL(primitive.url()).hash, '#groups')
  assert.equal(await primitive.evaluate(() => history.state), 'current')
  await closeGroup(primitive)
  await primitive.goBack({ timeout: 5000 })
  await primitive.waitForURL('**/#apis')
  assert.equal(await primitive.evaluate(() => history.state), 'original')
  await primitive.context().close()

  // Mount the actual hook with a minimal lifecycle adapter so an empty-hash
  // overview can have a rejecting guard, which no production overview exposes.
  const workspaceSource = await readFile(
    new URL('./shared/src/useWorkspace.ts', import.meta.url),
    'utf8',
  )
  const compiledWorkspace = ts.transpileModule(workspaceSource, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText
  for (const historyOnly of [true, false]) {
    const emptyHash = await browser.newPage({ locale: 'en-US' })
    await emptyHash.route('**/workspace-history-harness*', (route) =>
      route.fulfill({
        contentType: 'text/html',
        body: '<!doctype html><title>History harness</title>',
      }),
    )
    await emptyHash.goto(origin + '/workspace-history-harness?source=1')
    await emptyHash.evaluate(() => {
      history.replaceState({ foreign: 'source' }, '', location.pathname + location.search)
      history.pushState({ foreign: 'target' }, '', '#groups')
    })
    await emptyHash.goBack({ timeout: 5000 })
    await emptyHash.evaluate(
      ({ compiledWorkspace, historyOnly }) => {
        if (historyOnly)
          Object.defineProperty(window, 'navigation', { value: undefined, configurable: true })
        else {
          const native = window.navigation
          Object.defineProperty(window, 'navigation', {
            configurable: true,
            value: {
              get currentEntry() {
                return native.currentEntry
              },
              addEventListener(type, listener) {
                native.addEventListener(type, (event) =>
                  listener({
                    hashChange: event.hashChange,
                    navigationType: event.navigationType,
                    destination: event.destination,
                    cancelable: event.navigationType === 'traverse' ? false : event.cancelable,
                    preventDefault: () => event.preventDefault(),
                  }),
                )
              },
              removeEventListener() {},
              traverseTo() {
                return { finished: Promise.reject(new Error('simulated restore failure')) }
              },
            },
          })
        }
        window.allowHistoryNavigation = false
        const exports = {}
        const modules = {
          vue: {
            ref: (value) => ({ value }),
            onMounted: (callback) => callback(),
            onUnmounted: () => {},
          },
          './api': {
            request: async () => ({}),
            message: () => '',
            APIError: class extends Error {},
          },
          './locale': { t: (key) => key },
        }
        new Function('require', 'exports', compiledWorkspace)((name) => modules[name], exports)
        exports.useWorkspace(['overview', 'groups'], () => window.allowHistoryNavigation)
      },
      { compiledWorkspace, historyOnly },
    )
    const warning = emptyHash.waitForEvent('dialog')
    await emptyHash.evaluate(() => history.forward())
    const notice = await warning
    assert.equal(notice.type(), 'alert')
    await notice.accept()
    const restored = new URL(emptyHash.url())
    assert.equal(restored.pathname, '/workspace-history-harness')
    assert.equal(restored.search, '?source=1')
    assert.equal(restored.hash, '')
    assert.equal(await emptyHash.evaluate(() => history.state.foreign), 'source')
    await emptyHash.evaluate(() => {
      window.allowHistoryNavigation = true
    })
    await emptyHash.goBack({ timeout: 5000 })
    assert.equal(new URL(emptyHash.url()).hash, '#groups')
    assert.equal(await emptyHash.evaluate(() => history.state.foreign), 'target')
    await emptyHash.context().close()
  }
  console.log('PASS workspace history guards and recovery')
} finally {
  await browser.close()
}
