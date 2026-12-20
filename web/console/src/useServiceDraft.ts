import { computed, ref, type Ref } from 'vue'
import type { Service, ServiceInput } from './consoleAPI'
import { newNode } from './servicePresentation'

export type ServiceDraft = Omit<ServiceInput, 'allow_cidrs'>
type ServiceForm = { id: string; draft: ServiceDraft; networks: string; initial: string }

export function servicePayload({ draft, networks }: ServiceForm): ServiceInput {
  return { ...draft, allow_cidrs: networks.split(/[\s,]+/).filter(Boolean) }
}

function normalizedDraft(form: ServiceForm) {
  const { governance, authentication, allow_cidrs, ...draft } = servicePayload(form)
  return JSON.stringify({
    ...draft,
    identifier: draft.identifier || undefined,
    allow_cidrs: [...allow_cidrs].sort(),
    governance: Object.entries(governance ?? {})
      .filter(([, value]) => !!value)
      .sort(([a], [b]) => a.localeCompare(b)),
    authentication: {
      ...authentication,
      scopes: authentication.scopes?.length ? authentication.scopes : undefined,
      token_allow_cidrs: authentication.token_allow_cidrs?.length
        ? authentication.token_allow_cidrs
        : undefined,
    },
  })
}

export function useServiceDraft(invalidQuantity: Ref<boolean>) {
  const form = ref<ServiceForm>()
  const dirty = computed(
    () =>
      !!form.value && (invalidQuantity.value || normalizedDraft(form.value) !== form.value.initial),
  )

  function open(row?: Service, owner?: string) {
    const current: ServiceForm = {
      id: row?.id ?? '',
      networks: row?.allow_cidrs?.join('\n') ?? '',
      initial: '',
      draft: {
        identifier: row?.identifier,
        edit_generation: row?.edit_generation,
        owner_product_id: row ? undefined : owner,
        authentication: row
          ? JSON.parse(JSON.stringify(row.authentication))
          : { type: 'signed_identity' },
        caller_identity: row
          ? JSON.parse(JSON.stringify(row.caller_identity))
          : { type: 'signed_jwt' },
        client_tls: row?.client_tls ? JSON.parse(JSON.stringify(row.client_tls)) : undefined,
        governance: row?.governance ? JSON.parse(JSON.stringify(row.governance)) : undefined,
        name: row?.name ?? '',
        scheme: row?.scheme ?? 'https',
        nodes: row ? row.nodes.map((node) => ({ ...node })) : [newNode('https')],
        balance: row?.balance ?? 'weighted_round_robin',
        health_interval_ms: row?.health_interval_ms ?? 10000,
        health_timeout_ms: row?.health_timeout_ms ?? 2000,
        unhealthy_threshold: row?.unhealthy_threshold ?? 3,
        healthy_threshold: row?.healthy_threshold ?? 2,
        description: row?.description ?? '',
        health_path: row?.health_path ?? '',
        breaker_failures: row?.breaker_failures ?? 0,
        breaker_cooldown_ms: row?.breaker_cooldown_ms ?? 0,
      },
    }
    current.initial = normalizedDraft(current)
    form.value = current
  }

  function close() {
    form.value = undefined
  }

  return { form, dirty, open, close }
}
