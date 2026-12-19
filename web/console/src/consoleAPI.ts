import { manageAPI } from '../../shared/src/pageData'
import type { Application, EffectiveGovernance, GovernanceLimits } from '../../shared/src/api'
import type { PlatformBrand } from '../../shared/src/usePlatform'

export interface APIListItem {
  id: string
  key: string
  name: string
  method: string
  path: string
  group_id: string
  group: string
  product_id: string
  product: string
  service_id: string
  service: string
  enabled: boolean
  published: boolean
  publication_status: 'draft' | 'published' | 'unpublished_changes'
  published_product_id?: string
  published_product?: string
  published_group_id?: string
  published_group?: string
  rate_per_minute: number
  generation: number
}

export interface APIListPage {
  items: APIListItem[]
  next_cursor?: string
}

const manage = manageAPI('/manage/admin')

function apiPage(params = new URLSearchParams()) {
  const query = params.toString()
  return manage.get<APIListPage>(query ? 'apis?' + query : 'apis')
}

async function apiSummaries(params = new URLSearchParams()) {
  const query = new URLSearchParams(params)
  query.set('limit', '100')
  query.delete('cursor')
  const items: APIListItem[] = []
  for (;;) {
    const page = await apiPage(query)
    items.push(...page.items)
    if (!page.next_cursor) return items
    query.set('cursor', page.next_cursor)
  }
}

export const admin = { ...manage, apiPage, apiSummaries }

export interface Product {
  generation: number
  id: string
  key: string
  name: string
  description: string
}
export interface ProductService {
  id: string
  identifier: string
  name: string
  owned: boolean
  owner_product_id: string
}
export interface Group {
  generation: number
  product_id: string
  product?: string
  key?: string
  id: string
  name: string
  description: string
}
export type GroupChoice = Pick<Group, 'id' | 'key' | 'name' | 'product_id' | 'product'>
export interface ServiceChoice {
  owner_product_id?: string
  shared_product_ids?: string[]
  id: string
  name: string
  enabled: boolean
  published_config?: { revision?: string; caller_identity?: { type: string } } | null
}
export type ServiceAuthType =
  | 'signed_identity'
  | 'none'
  | 'basic'
  | 'bearer'
  | 'api_key'
  | 'oauth2_client_credentials'
export interface ServiceAuthentication {
  type: ServiceAuthType
  profile_id?: string
  header?: string
  token_endpoint?: string
  token_allow_cidrs?: string[]
  client_authentication?: 'client_secret_basic' | 'client_secret_post'
  scopes?: string[]
}
export interface AuthProfile {
  active_expires_at: string | null
  pending_expires_at: string | null
  id: string
  kind: string
  name: string
  enabled: boolean
  active_credential_id?: string
  pending_credential_id?: string
  credentials?: { id: string; state: string; created_at: string }[]
}
export interface ServiceNode {
  host: string
  port: number
  weight: number
  role: 'primary' | 'backup' | 'disabled'
}
export interface ServiceConfig {
  authentication: ServiceAuthentication
  caller_identity: { type: 'signed_jwt' | 'none' }
  client_tls?: { profile_id: string }
  governance?: GovernanceLimits
  revision?: string
  identifier: string
  scheme: 'http' | 'https'
  nodes: ServiceNode[]
  balance: 'weighted_round_robin' | 'least_connections'
  health_interval_ms: number
  health_timeout_ms: number
  unhealthy_threshold: number
  healthy_threshold: number
  allow_cidrs: string[]
  health_path: string
  breaker_failures: number
  breaker_cooldown_ms: number
}
export type ServiceInput = Omit<ServiceConfig, 'identifier'> & {
  edit_generation?: number
  owner_product_id?: string
  identifier?: string
  name: string
  description: string
}
export interface ServiceCredential {
  id: string
  secret: string
}
export interface ServiceRegistration {
  id: string
  identifier: string
  credential?: ServiceCredential
}
export interface Service extends ServiceConfig {
  owner_product_id: string
  owner_product?: string
  shared_product_ids: string[]
  draft_generation: number
  edit_generation: number
  pending_changes: boolean
  can_apply: boolean
  id: string
  name: string
  description: string
  enabled: boolean
  published: boolean
  published_config: ServiceConfig | null
  deployment?: ServiceDeployment
  referenced_apis: ServiceAPIReference[]
  has_active_credential: boolean
  active_credential_id?: string
  pending_credential_id?: string
}
export interface WorkbenchService {
  name: string
  enabled: boolean
  applied: ServiceConfig | null
  pending?: ServiceConfig
  pendingGeneration?: number
}

export interface ServiceAPIReference {
  id: string
  name: string
  method: string
  path: string
  service_path: string
  status: 'published' | 'unpublished' | 'pending_attach' | 'pending_switch'
}
export interface ProbeStatus {
  code: string
  latency_ms: number
  status?: number
}
export interface ServiceProbe extends ProbeStatus {
  kind: 'health' | 'reachability'
  results: (ProbeStatus & { host: string; port: number })[]
}
export interface RegressionItem {
  previous?: { preview_at: string; offline: 'passed' | 'failed'; revision_changed: boolean }
  dataset_rows: number
  fixture_kind: 'raw' | 'validation' | 'single' | 'websocket' | 'sse' | 'ndjson'
  api_id: string
  case_key: string
  successful: boolean
  offline: 'pending' | 'running' | 'passed' | 'failed'
  differences: string[]
  live: 'untested' | 'running' | 'passed' | 'failed' | 'unknown'
  live_differences: string[]
}
export interface RegressionReport {
  id: string
  status: 'running' | 'passed' | 'failed' | 'cancelled'
  total: number
  passed: number
  remaining: number
  uncovered: string[]
  items: RegressionItem[]
}
export interface ServiceApplyPreview {
  revision: string
  id: string
  expires_at: string
  validation_error?: string
  service: {
    current: ServiceConfig | null
    proposed: ServiceConfig
    id: string
    regression?: { digest: string; total: number; uncovered: string[]; live_eligible: string[] }
    affected_inbound?: { id: string; name: string; method: string; path: string }[]
    affected_apis: { id: string; name: string; method: string; path: string }[]
    probe?: ServiceProbe
  }
  effective_governance: Record<string, EffectiveGovernance>
}
export interface ServiceHistoryRecord {
  id: number
  actor_name?: string
  created_at: string
  note: string
  current: boolean
  config: ServiceConfig
}
export type DeploymentStatus =
  | 'submitted'
  | 'deploying'
  | 'effective'
  | 'partially_failed'
  | 'offline'
  | 'unavailable'
  | 'superseded'

export interface RuntimeProbe {
  at: string
  code: string
  status?: number
  latency_ms: number
}
export interface ServiceRuntime {
  observed_at: string
  expires_at: string
  draining: number
  nodes: {
    role: 'primary' | 'backup' | 'disabled'
    state:
      | 'primary'
      | 'standby'
      | 'failover'
      | 'disabled'
      | 'probe_failure'
      | 'passive_failure'
      | 'circuit_open'
    active: number
    first?: RuntimeProbe
    history: RuntimeProbe[]
  }[]
}

export interface ServiceDeployment {
  status: DeploymentStatus
  ready: number
  total: number
  serving: number
  offline: number
  target_release_id: number
  instances: {
    id: string
    state: 'effective' | 'deploying' | 'failed' | 'unavailable'
    serving: boolean
    loaded_addresses: string[]
    loaded_generation: number
    runtime?: ServiceRuntime
  }[]
}
export interface GatewayStatus {
  instance_id: string
  release_id: number
  generation: number
  schema_version: number
  attempted_generation: number
  desired_generation?: number
  error?: string
}
export interface DeveloperIdentity {
  name: string
  kind: 'individual' | 'organization'
  note: string
}
export interface CreateDeveloper extends DeveloperIdentity {
  email: string
  api_ids: string[]
}
export interface DeveloperProfile extends DeveloperIdentity {
  contact: string
  phone: string
}
export interface Developer extends DeveloperProfile {
  id: string
  email: string
  enabled: boolean
  account_enabled: boolean
  must_change_password: boolean
  temporary_password_expires_at?: string
  created_at: string
  api_ids: string[]
  application_count: number
}
export interface DeveloperDetail extends Developer {
  grant_generation: number
  applications: Application[]
}
export interface TemporaryLogin {
  id: string
  email: string
  initial_password: string
  expires_at: string
}
export interface Deployment {
  status: DeploymentStatus
  instances: {
    id: string
    name: string
    snapshot_digest: string
    expected_digest: string
    required_generation: number
    loaded_generation: number
    ready: boolean
    last_seen?: string
    confirmed_at?: string
    deadline: string
    error?: string
  }[]
}
export interface Version {
  deployment: Deployment
  current_deployment?: Deployment
  kind: 'api' | 'bundle' | 'rollback' | 'service' | 'policy' | 'system'
  can_restore: boolean
  id: number
  active: boolean
  actor_type: 'account' | 'operator_account' | 'management_client' | 'external_operator'
  actor_name?: string
  note: string
  route_count: number
  service_count: number
  created_at: string
}
export interface Audit {
  actor: string
  actor_type?: string
  credential_id?: string
  request_id?: string
  operator_issuer?: string
  operator_subject?: string
  oauth_client_id?: string
  action: string
  subject: string
  subject_name: string
  occurred_at: string
}
export interface SettingsData extends PlatformBrand {
  max_streams_per_application: number
  max_streams_per_api: number
  max_streams_per_service: number
  max_streams_per_instance: number
  session_minutes: number
  token_seconds: number
  default_timeout_ms: number
  default_rate_per_minute: number
  default_breaker_failures: number
  default_breaker_cooldown_ms: number
  call_retention_days: number
  audit_retention_days: number
}

export interface SharedSchemaRevision {
  key: string
  revision: string
  definition: import('../../shared/src/api').Schema
}
export interface SharedSchema {
  id: string
  key: string
  name: string
  description: string
  generation: number
  definition: import('../../shared/src/api').Schema
  published_revision?: string | null
}
