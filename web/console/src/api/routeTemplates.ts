import type { APIRoute, RequestSpec } from '../../../shared/src/api'
import { inferPathParameters, matchBindings } from './editor'
import { requestFormat, responseMode, enableWebhook } from './formats'
export function newRoute(): APIRoute {
  return {
    name: '',
    description: '',
    group_id: '',
    upstream_id: '',
    method: 'GET',
    path: '/api/',
    upstream_method: 'GET',
    upstream_path: '/',
    timeout_ms: 0,
    rate_per_minute: 0,
    public_request: { format: 'none' },
    upstream_request: { format: 'none' },
    bindings: [],
    public_response: { mode: 'single', format: 'json', status: 200 },
    outcome: { success_statuses: [200], errors: [] },
  }
}

export const scenarios = [
  ['detail', 'GET', '查询详情', 'Get by ID'],
  ['list', 'GET', '分页查询', 'Paginated list'],
  ['create', 'POST', '创建资源', 'Create'],
  ['update', 'PUT', '更新资源', 'Update'],
  ['delete', 'DELETE', '删除资源', 'Delete'],
  ['upload', 'POST', '上传文件', 'Upload'],
  ['download', 'GET', '下载文件', 'Download'],
  ['sse', 'GET', '事件流 SSE', 'Event stream'],
  ['ndjson', 'GET', '记录流 NDJSON', 'NDJSON stream'],
  ['websocket', 'GET', '双向消息', 'WebSocket'],
  ['webhook', 'POST', '接收 Webhook', 'Receive webhook'],
] as const
export type Scenario = (typeof scenarios)[number][0]
export function buildRoute(scenario: Scenario, resource: string) {
  const route = newRoute()
  const template = scenarios.find((item) => item[0] === scenario)!
  route.method = route.upstream_method = template[1]
  const item = ['detail', 'update', 'delete'].includes(scenario)
  route.key = resource + '.' + scenario
  route.upstream_path = '/' + resource + (item ? '/{id}' : '')
  route.path = (scenario === 'webhook' ? '/api/webhooks' : '/api') + route.upstream_path
  if (scenario === 'list') {
    const query = (): NonNullable<RequestSpec['query']> => ({
      page: { schema: { type: 'integer', minimum: 1 } },
      pageSize: { schema: { type: 'integer', minimum: 1 } },
    })
    route.public_request.query = query()
    route.public_request.query.page.default = 1
    route.public_request.query.pageSize.default = 20
    route.upstream_request.query = query()
  }
  if (scenario === 'create' || scenario === 'update') {
    requestFormat(route, 'public', 'json', true)
    requestFormat(route, 'upstream', 'json', true)
  }
  if (scenario === 'upload') requestFormat(route, 'public', 'raw')
  if (scenario === 'download') responseMode(route, 'raw')
  if (scenario === 'websocket' || scenario === 'ndjson' || scenario === 'sse')
    responseMode(route, scenario)
  if (scenario === 'webhook') enableWebhook(route)
  inferPathParameters(route)
  matchBindings(route)
  return route
}
