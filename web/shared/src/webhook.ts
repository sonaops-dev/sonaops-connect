import type { Schema } from './api'
export interface EventType {
  id: string
  key: string
  version: string
  group_id: string
  schema: Schema
}
export interface ManagedEvent extends EventType {
  source_id?: string
  published: boolean
  developer_ids?: string[]
}
export interface EndpointConfig {
  url: string
  event_type_ids: string[]
}
export interface EventEndpoint extends EndpointConfig {
  id: string
  application_id: string
  developer_id: string
  revision: number
  verified: boolean
  enabled: boolean
  created_at: string
  rotated_at?: string
}
export function eventLabel(event: EventType) {
  return event.key + ' · ' + event.version
}
export function endpointState(endpoint: EventEndpoint) {
  return !endpoint.verified ? 'wh.unverified' : endpoint.enabled ? 'common.enabled' : 'wh.paused'
}
export interface DeliverySummary {
  total: number
  succeeded: number
  failed: number
  p50_ms: number | null
  backlog: {
    pending: number
    sending: number
    due: number
    oldest_seconds: number | null
    failed: number
    failed_over_day: number
    failures: { reason: string; count: number }[]
  }
  p95_ms: number | null
  failures: { reason: string; count: number }[]
}
export interface Delivery {
  id: string
  event_id: string
  event_key: string
  event_type: string
  version: string
  revision: number
  synthetic: boolean
  endpoint_id: string
  created_at: string
  updated_at: string
  state: 'pending' | 'sending' | 'succeeded' | 'failed' | 'cancelled'
  attempts: number
  replays: number
  last_reason?: string
  last_status?: number
  next_attempt_at: string
}
export interface Attempt {
  number: number
  started_at: string
  finished_at?: string
  outcome: 'sending' | 'succeeded' | 'retry' | 'failed' | 'cancelled' | 'lease_expired'
  reason?: string
  status?: number
}
