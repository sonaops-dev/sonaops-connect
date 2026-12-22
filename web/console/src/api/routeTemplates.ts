import type { APIRoute, RequestSpec } from '../../../shared/src/api'
import { inferPathParameters, matchBindings } from './editor'
import { requestFormat, responseMode } from './formats'
import { firstPublicRoutePrefix } from './publicRoutePath'
export function newRoute(): APIRoute {
  return {
    name: '',
    description: '',
    group_id: '',
    service_id: '',
    method: 'GET',
    path: firstPublicRoutePrefix,
    service_method: 'GET',
    service_path: '/',
    timeout_ms: 0,
    rate_per_minute: 0,
    request_mode: 'passthrough',
    response_mode: 'transform',
    public_request: { format: 'none' },
    service_request: { format: 'none' },
    bindings: [],
    public_response: { mode: 'single', format: 'json', status: 200 },
    outcome: { success_statuses: [200], errors: [] },
  }
}

export const scenarios = [
  ['detail', 'GET', 'routeTemplate.scenario.detail'],
  ['list', 'GET', 'routeTemplate.scenario.list'],
  ['create', 'POST', 'routeTemplate.scenario.create'],
  ['update', 'PUT', 'routeTemplate.scenario.update'],
  ['delete', 'DELETE', 'routeTemplate.scenario.delete'],
  ['upload', 'POST', 'routeTemplate.scenario.upload'],
  ['download', 'GET', 'routeTemplate.scenario.download'],
  ['sse', 'GET', 'routeTemplate.scenario.sse'],
  ['ndjson', 'GET', 'routeTemplate.scenario.ndjson'],
  ['websocket', 'GET', 'routeTemplate.scenario.websocket'],
] as const
export type Scenario = (typeof scenarios)[number][0]
export function buildRoute(scenario: Scenario, resource: string) {
  const route = newRoute()
  route.request_mode = 'transform'
  const template = scenarios.find((item) => item[0] === scenario)!
  route.method = route.service_method = template[1]
  const item = ['detail', 'update', 'delete'].includes(scenario)
  route.key = resource + '.' + scenario
  route.service_path = '/' + resource + (item ? '/{id}' : '')
  route.path = firstPublicRoutePrefix + route.service_path.slice(1)
  if (scenario === 'list') {
    const query = (): NonNullable<RequestSpec['query']> => ({
      page: { schema: { type: 'integer', minimum: 1 } },
      pageSize: { schema: { type: 'integer', minimum: 1 } },
    })
    route.public_request.query = query()
    route.public_request.query.page.default = 1
    route.public_request.query.pageSize.default = 20
    route.service_request.query = query()
  }
  if (scenario === 'create' || scenario === 'update') {
    requestFormat(route, 'public', 'json', true)
    requestFormat(route, 'service', 'json', true)
  }
  if (scenario === 'upload') requestFormat(route, 'public', 'raw')
  if (scenario === 'download') responseMode(route, 'raw')
  if (scenario === 'websocket' || scenario === 'ndjson' || scenario === 'sse')
    responseMode(route, scenario)
  inferPathParameters(route)
  matchBindings(route)
  return route
}
