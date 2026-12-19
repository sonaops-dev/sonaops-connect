import { locale } from './locale'
export type Period = '1h' | '24h' | '7d'
export function period(params: URLSearchParams): Period {
  const value = params.get('range')
  return value === '1h' || value === '7d' ? value : '24h'
}
export interface Samples {
  count: number
  p50_ms: number | null
  p95_ms: number | null
  p99_ms: number | null
}
export interface Stats {
  total: number
  success: number
  rejected: number
  canceled: number
  errors: number
  http: Samples
  stream: Samples
  stream_total: number
  websocket: { count: number }
}
export type Bucket = Stats & { from: string; to: string }
export type Traffic = Bucket & {
  previous: Stats
  retained_from: string
  comparison_complete: boolean
  buckets: Bucket[]
}
export interface Rank {
  id: string
  name: string
  method: string
  path: string
  total: number
  success: number
  rejected: number
  http_count: number
  errors: number
  p95_ms: number | null
}
export function rate(success: number, total: number) {
  return total
    ? (success / total).toLocaleString(locale.value, { style: 'percent', maximumFractionDigits: 2 })
    : '-'
}
export type Metric = {
  kind: 'volume' | 'rate' | 'latency' | 'errors' | 'apps' | 'apis'
  label: string
  value: string | number
  current?: number | null
  previous?: number | null
  points?: boolean
}
export const colors = {
  success: '#165DFF',
  rejected: '#F58E23',
  canceled: '#86909C',
  errors: '#F53F3F',
}
