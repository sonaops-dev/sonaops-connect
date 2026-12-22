import { inject, type InjectionKey } from 'vue'
import type { Session } from '../../shared/src/api'
export interface ConsoleAccess {
  can: (scope: string, kind?: string, id?: string) => boolean
  isAdmin: () => boolean
  refreshPermissions: () => Promise<void>
}
export const consoleAccessKey: InjectionKey<ConsoleAccess> = Symbol('consoleAccess')
export function sessionCan(
  session: Session | undefined,
  scope: string,
  kind?: string,
  id?: string,
) {
  if (session?.role === 'admin') return true
  if (!session?.scopes?.includes(scope)) return false
  if (!kind) return true
  return !!session.permissions?.some(
    (p) => p.scope === scope && p.resource_kind === kind && p.resource_id === id,
  )
}
export function useConsoleAccess() {
  return inject(consoleAccessKey, {
    can: () => false,
    isAdmin: () => false,
    refreshPermissions: async () => {},
  })
}
