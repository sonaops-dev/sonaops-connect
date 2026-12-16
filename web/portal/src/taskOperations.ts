import type { Application, PublicAPI, PublicTaskOperation } from '../../shared/src/api'

export function sameTaskVersion(left?: PublicTaskOperation, right?: PublicTaskOperation) {
  return !!left && !!right && left.family === right.family && left.version === right.version
}

export function taskPeers(catalog: PublicAPI[], active: PublicAPI | undefined, apiIDs?: string[]) {
  return catalog.filter(
    (api) =>
      api.id && sameTaskVersion(api.task, active?.task) && (!apiIDs || apiIDs.includes(api.id)),
  )
}

// Only used to select the application context in the UI. Each API request goes
// through Gateway token verification and current grants.
export function taskApplication(token: string, applications: Application[]) {
  const segments = token.trim().split('.')
  if (segments.length !== 3) return undefined
  try {
    const payload = segments[1].replace(/-/g, '+').replace(/_/g, '/')
    const subject = JSON.parse(atob(payload))?.sub
    return applications.find((application) => application.enabled && application.id === subject)
  } catch {
    return undefined
  }
}
