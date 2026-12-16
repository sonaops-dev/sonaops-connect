import { manageAPI } from '../../shared/src/pageData'
import type { Application, GovernanceLimits } from '../../shared/src/api'
import type { PlatformBrand } from '../../shared/src/usePlatform'

export const admin = manageAPI('/manage/admin')

export interface Group {
  key?: string
  id: string
  name: string
  description: string
}
export interface UpstreamChoice {
  id:string
  name:string
  enabled:boolean
  published_config?:{revision?:string}|null
}
export interface UpstreamConfig {
  governance?: GovernanceLimits
  revision?: string
  name: string
  identifier: string
  description: string
  scheme: 'http' | 'https'
  host: string
  port: number
  allow_cidrs: string[]
  timeout_ms: number
  health_path: string
  breaker_failures: number
  breaker_cooldown_ms: number
}
export type UpstreamInput = Omit<UpstreamConfig, 'identifier' | 'scheme' | 'host' | 'port'> & { address: string; identifier?: string }
export interface UpstreamCredential {
  id: string
  secret: string
}
export interface UpstreamRegistration {
  id: string
  identifier: string
  credential: UpstreamCredential
}
export interface Upstream extends UpstreamConfig {
  id: string
  enabled: boolean
  published: boolean
  published_config: UpstreamConfig | null
  referenced_apis: { id: string; name: string; published: boolean; draft: boolean }[] | null
  has_active_credential: boolean
  active_credential_id?: string
  pending_credential_id?: string
}
export interface UpstreamVersion {
  id: number
  created_at: string
  note: string
  active: boolean
  config: UpstreamConfig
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
  status: 'submitted'|'deploying'|'effective'|'partially_failed'
  instances: {id:string;required_generation:number;loaded_generation:number;ready:boolean;last_seen?:string;deadline:string;error?:string}[]
}
export interface Version {
  deployment: Deployment
  id: number
  active: boolean
  actor: string
  note: string
  route_count: number
  upstream_count: number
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
  occurred_at: string
}
export interface SettingsData extends PlatformBrand {
  max_streams_per_application: number
  max_streams_per_api: number
  max_streams_per_upstream: number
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
