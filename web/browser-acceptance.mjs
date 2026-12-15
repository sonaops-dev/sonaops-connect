import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { chromium } from 'playwright'

if (!process.argv[2]) throw new Error('Usage: pnpm test:browser <isolated acceptance settings.env>')
const settings = Object.fromEntries(
  (await readFile(process.argv[2], 'utf8'))
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const separator = line.indexOf('=')
      return [line.slice(0, separator), line.slice(separator + 1)]
    }),
)
assert.equal(settings.UPSTREAM_NAMES, 'fixture', 'Use an isolated acceptance stack')
for (const name of ['CONSOLE_ORIGIN', 'PORTAL_ORIGIN', 'AUTH_ISSUER']) {
  assert.equal(new URL(settings[name]).hostname, '127.0.0.1')
}
const bootstrap = (await readFile(join(settings.CONFIG_DIR, 'secrets/bootstrap_token'), 'utf8')).trim()
const consoleOrigin = settings.CONSOLE_ORIGIN
const portalOrigin = settings.PORTAL_ORIGIN
const operator = 'browser-operator@fixture.invalid'
const developer = 'browser-developer@fixture.invalid'
const password = randomBytes(24).toString('base64url')
const browser = await chromium.launch({ channel: 'chromium' })
const admin = await browser.newPage({ viewport: { width: 1360, height: 900 } })
const portal = await browser.newPage({ viewport: { width: 1200, height: 830 }, acceptDownloads: true })
admin.setDefaultTimeout(10_000)
portal.setDefaultTimeout(10_000)
const errors = []
const progress = []
for (const page of [admin, portal]) {
  page.on('response', response => {
    const url = new URL(response.url())
    if (url.pathname.startsWith('/assets/')) return
    progress.push([response.request().method(), url.pathname, response.status()].join(' '))
  })
}
for (const page of [admin, portal]) page.on('pageerror', (error) => errors.push(error.message))

function locator(page, role, name) {
  return page.getByRole(role, { name, exact: true })
}

async function button(page, name) {
  await locator(page, 'button', name).first().click()
}

async function link(page, name) {
  await locator(page, 'link', name).first().click()
}

async function login(page, email) {
  await page.getByLabel('邮箱', { exact: true }).fill(email)
  await page.getByLabel('密码', { exact: true }).fill(password)
  await button(page, '登录')
  await locator(page, 'heading', '概览').waitFor()
}

async function row(page, name) {
  const value = page.getByRole('row').filter({ hasText: name }).first()
  await value.waitFor()
  return value
}

async function submit(page, path, label, status = 200) {
  const response = page.waitForResponse(
    (res) =>
      new URL(res.url()).pathname === path &&
      ['POST', 'PATCH', 'DELETE', 'PUT'].includes(res.request().method()),
  )
  await button(page, label)
  const completed = await response
  assert.equal(completed.status(), status, path + ' returned unexpected status')
  return completed
}

async function requestField(page, index, from, to, type) {
  await button(page, '添加请求字段')
  await page.getByLabel('请求字段来源').nth(index).fill(from)
  await page.getByLabel('请求字段目标').nth(index).fill(to)
  await page.locator('.map-row').nth(index).getByLabel('类型').selectOption(type)
  await page.locator('.map-row').nth(index).getByLabel('必填').check()
}

try {
  await admin.goto(consoleOrigin)
  await portal.goto(portalOrigin)
  await locator(portal, 'link', '登录开发者门户').waitFor()
  await button(admin, '创建首个管理员')
  await admin.getByLabel('初始化令牌').fill(bootstrap)
  await admin.getByLabel('管理员邮箱').fill(operator)
  await admin.getByLabel('密码', { exact: true }).fill(password)
  await button(admin, '创建管理员')
  await login(admin, operator)
  await link(admin, 'API 管理')
  await admin.getByText('尚未配置 API', { exact: true }).waitFor()

  await link(admin, 'API 分组')
  await button(admin, '新建分组')
  await admin.getByLabel('名称', { exact: true }).fill('Browser Protocol')
  await submit(admin, '/manage/admin/groups', '保存', 201)
  await row(admin, 'Browser Protocol')
  await link(admin, '上游服务')
  await button(admin, '注册上游')
  await admin.getByLabel('上游名称').fill('Browser Fixture')
  await admin.getByLabel('部署目标').selectOption('fixture')
  await submit(admin, '/manage/admin/upstreams', '注册', 201)
  await row(admin, 'Browser Fixture')

  await link(admin, 'API 管理')
  await button(admin, '新建 API')
  await admin.getByLabel('API 名称').fill('Browser Echo')
  await admin.getByLabel('所属分组').selectOption({ label: 'Browser Protocol' })
  await admin.getByLabel('公开方法').selectOption('POST')
  await admin.getByLabel('公开路径').fill('/openapi/v1/browser/{segment}')
  await admin.getByLabel('上游', { exact: true }).selectOption({ label: 'Browser Fixture' })
  await admin.getByLabel('上游方法').selectOption('POST')
  await admin.getByLabel('上游路径').fill('/protocol/{segment}')
  await requestField(admin, 0, 'path.segment', 'path.segment', 'string')
  await requestField(admin, 1, 'query.in', 'query.out', 'string')
  await requestField(admin, 2, 'body.input', 'body.value', 'integer')
  await button(admin, '添加响应字段')
  await admin.getByLabel('响应字段来源').fill('result.value')
  await admin.getByLabel('响应字段目标').fill('value')
  const created = await (await submit(admin, '/manage/admin/apis', '保存草稿', 201)).json()
  await row(admin, 'Browser Echo')

  await link(admin, '发布版本')
  await button(admin, '发布版本')
  await admin.getByLabel('操作备注').fill('Browser acceptance release')
  await locator(admin.getByRole('dialog'), 'button', '发布版本').click()
  await row(admin, 'Browser acceptance release')

  await link(admin, '开发者')
  await button(admin, '邀请开发者')
  await admin.getByLabel('名称', { exact: true }).fill('Browser Developer')
  await admin.getByLabel('邮箱', { exact: true }).fill(developer)
  await submit(admin, '/manage/admin/developers', '生成邀请', 201)
  const inviteDialog = admin.getByRole('dialog')
  await inviteDialog.getByText('仅在本次显示。', { exact: false }).waitFor()
  const invitation = (await inviteDialog.locator('code').textContent()).trim()
  await locator(inviteDialog, 'button', '关闭').click()

  await button(portal, '我有邀请令牌')
  await portal.getByLabel('邀请令牌').fill(invitation)
  await portal.getByLabel('密码', { exact: true }).fill(password)
  await button(portal, '激活账号')
  await login(portal, developer)
  await link(portal, '我的应用')
  await portal.getByText('你还没有应用', { exact: true }).waitFor()
  await button(portal, '创建应用')
  await portal.getByLabel('应用名称').fill('Browser Application')
  const app = await (await submit(portal, '/manage/portal/applications', '保存应用', 201)).json()
  await row(portal, 'Browser Application')
  await button(portal, '应用凭证')
  const credential = await (
    await submit(portal, '/auth/apps/' + app.id + '/credentials', '生成新凭证', 201)
  ).json()
  await portal.getByText(credential.app_secret, { exact: true }).waitFor()
  await button(portal, '我已保存，移除显示')
  await portal.getByText(credential.app_secret, { exact: true }).waitFor({ state: 'detached' })
  await locator(portal.getByRole('dialog'), 'button', '关闭').click()

  await link(portal, 'API 文档')
  await row(portal, 'Browser Echo')
  await button(portal, '查看文档')
  const download = portal.waitForEvent('download')
  await link(portal.getByRole('dialog'), '下载 OpenAPI')
  const file = await download
  const specification = JSON.parse(await readFile(await file.path(), 'utf8'))
  assert.ok(specification.paths['/openapi/v1/browser/{segment}'].post)
  await locator(portal.getByRole('dialog'), 'button', '申请权限').click()
  await portal.getByLabel('应用', { exact: true }).selectOption({ label: 'Browser Application' })
  await submit(portal, '/manage/portal/permissions', '提交申请', 201)
  await link(admin, '权限审批')
  assert.match(await (await row(admin, 'Browser Application')).innerText(), /待审批/)
  await button(admin, '授权')
  await submit(admin, '/manage/admin/permissions', '确认')
  await (await row(admin, 'Browser Application')).getByText('已授权', { exact: true }).waitFor()

  const tokenResponse = await fetch(settings.AUTH_ISSUER + '/oauth/token', {
    method: 'POST',
    headers: {
      Authorization:
        'Basic ' + Buffer.from(credential.app_key + ':' + credential.app_secret).toString('base64'),
    },
    body: new URLSearchParams({ grant_type: 'client_credentials' }),
  })
  assert.equal(tokenResponse.status, 200)
  const token = (await tokenResponse.json()).access_token
  await button(portal, '调试')
  assert.equal(await portal.getByLabel('API', { exact: true }).inputValue(), created.id)
  await portal.getByLabel('Bearer 令牌').fill(token)
  await portal.getByLabel('路径参数 segment').fill('browser')
  await portal.getByLabel('查询参数').fill('in=portal')
  await portal.getByLabel('JSON 请求体').fill('{"input": 12}')
  await submit(portal, '/openapi/v1/browser/browser', '发送请求')
  await portal.getByText('HTTP 200', { exact: true }).waitFor()
  const envelope = JSON.parse(await portal.locator('.debug-response pre').textContent())
  assert.deepEqual(envelope.data, { value: 12 })
  assert.ok(envelope.request_id)

  await button(admin, '撤销')
  await submit(admin, '/manage/admin/permissions', '确认')
  await submit(portal, '/openapi/v1/browser/browser', '发送请求', 403)
  await portal.getByText('HTTP 403', { exact: true }).waitFor()
  await button(portal, '清除令牌')
  assert.equal(await portal.getByLabel('Bearer 令牌').inputValue(), '')
  await link(portal, '授权记录')
  await (await row(portal, 'Browser Echo')).getByText('已撤销', { exact: true }).waitFor()
  await portal.setViewportSize({ width: 390, height: 844 })
  await button(portal, '打开导航')
  await link(portal, '接入指南')
  await locator(portal, 'heading', '接入指南').waitFor()
  assert.deepEqual(errors, [])
  console.log(
    'PASS Chromium browser console and portal: bootstrap, OIDC login, route mapping and publish, invitation, app credentials, OpenAPI download, approval, debug, revocation and mobile navigation',
  )
} catch (error) {
  console.error(progress.slice(-16).join('\n'))
  throw error
} finally {
  await browser.close()
}
