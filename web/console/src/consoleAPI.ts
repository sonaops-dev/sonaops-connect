import { manageAPI } from '../../shared/src/pageData'

export const admin = manageAPI('/manage/admin')

export interface Group {
  id: string
  name: string
  description: string
}
export interface Upstream {
  id: string
  name: string
  target: string
  enabled: boolean
}
export interface Developer {
  id: string
  name: string
  email: string
  kind: string
  enabled: boolean
  invite_pending: boolean
}
export interface Version {
  id: number
  active: boolean
  actor: string
  note: string
  route_count: number
  created_at: string
}
export interface Audit {
  actor: string
  action: string
  subject: string
  occurred_at: string
}
export interface SettingsData {
  title: string
  support_email: string
  retention_days: number
}
