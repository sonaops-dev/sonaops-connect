import { computed, type ComputedRef } from 'vue'
import { useConsoleAccess } from '../access'
import { admin, type Service, type WorkbenchService } from '../consoleAPI'
import { useResourceData } from '../useResourceData'

export function useApiWorkbenchService(serviceID: ComputedRef<string | undefined>) {
  const access = useConsoleAccess()
  const authorizedID = computed(() => {
    const id = serviceID.value
    return id && access.can('services:read', 'service', id) ? id : ''
  })
  const request = useResourceData(authorizedID, (id) => admin.get<Service>('services/' + id))
  const service = computed<WorkbenchService | undefined>(() => {
    const item = request.data.value
    if (!item) return
    const result: WorkbenchService = {
      name: item.name,
      enabled: item.enabled,
      applied: item.published_config,
    }
    if (item.pending_changes && access.can('services:test', 'service', item.id)) {
      const {
        authentication,
        caller_identity,
        client_tls,
        governance,
        identifier,
        scheme,
        nodes,
        balance,
        health_interval_ms,
        health_timeout_ms,
        unhealthy_threshold,
        healthy_threshold,
        allow_cidrs,
        health_path,
        breaker_failures,
        breaker_cooldown_ms,
      } = item
      result.pending = {
        authentication,
        caller_identity,
        client_tls,
        governance,
        identifier,
        scheme,
        nodes,
        balance,
        health_interval_ms,
        health_timeout_ms,
        unhealthy_threshold,
        healthy_threshold,
        allow_cidrs,
        health_path,
        breaker_failures,
        breaker_cooldown_ms,
      }
      result.pendingGeneration = item.draft_generation
    }
    return result
  })
  return {
    service,
    blocked: computed(() => !!authorizedID.value && request.status.value !== 'ready'),
    busy: request.busy,
    error: request.error,
    refresh: request.refresh,
  }
}
