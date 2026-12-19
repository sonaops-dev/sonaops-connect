import { displayLimit } from '../../shared/src/limitPresentation'
import { t } from '../../shared/src/locale'
import type { MessageKey } from '../../shared/src/locale'
import type { GovernanceLimits } from '../../shared/src/api'
import type { AuthProfile, ServiceConfig } from './consoleAPI'
import { callerIdentityOptions, nodeAddress, serviceAuthOptions } from './servicePresentation'

type Value = string | number | undefined
type Field = {
  label: MessageKey
  read: (config: ServiceConfig) => Value
  format?: (value: Value) => string
}

function sortedList(values?: string[]) {
  return values?.length ? [...values].sort().join(', ') : undefined
}

export function profileLabel(profiles: AuthProfile[], id: string) {
  const name = profiles.find((profile) => profile.id === id)?.name
  if (!name) return t('serviceChanges.profileUnavailable')
  return profiles.some((profile) => profile.id !== id && profile.name === name)
    ? name + ' · ' + id.slice(-6)
    : name
}
export function milliseconds(n: number) {
  return n % 1000 ? n + ' ms' : n / 1000 + ' s'
}
function inherited(value: Value) {
  return value ? String(value) : t('serviceChanges.platformDefault')
}

const limits: [keyof GovernanceLimits, MessageKey][] = [
  ['application_rate_per_minute', 'governance.applicationRate'],
  ['api_rate_per_minute', 'governance.apiRate'],
  ['service_rate_per_minute', 'governance.serviceRate'],
  ['instance_rate_per_minute', 'governance.instanceRate'],
  ['max_streams_per_application', 'settings.applicationStreams'],
  ['max_streams_per_api', 'settings.apiStreams'],
  ['max_streams_per_service', 'settings.serviceStreams'],
  ['max_streams_per_instance', 'settings.instanceStreams'],
  ['rate_per_minute', 'apIs.rateLimit'],
  ['timeout_ms', 'governance.serviceTimeoutCap'],
  ['max_stream_bytes', 'workspace.streamSize'],
  ['max_stream_duration_ms', 'workspace.streamDuration'],
]

export function serviceChanges(
  current: ServiceConfig | null,
  next: ServiceConfig,
  profiles: AuthProfile[],
) {
  const profileName = (value: Value) =>
    value ? profileLabel(profiles, String(value)) : t('serviceChanges.notConfigured')
  const fields: Field[] = [
    {
      label: 'serviceForm.serviceAddress',
      read: ({ scheme, nodes }) =>
        nodes
          .map(
            (node) =>
              nodeAddress(scheme, node) +
              ' · ' +
              t(`nodes.${node.role}`) +
              ' · ' +
              t('nodes.weight') +
              ' ' +
              node.weight,
          )
          .join(', '),
    },
    { label: 'nodes.balance', read: (config) => t(`nodes.${config.balance}`) },
    { label: 'nodes.health_interval_ms', read: (config) => config.health_interval_ms },
    { label: 'nodes.health_timeout_ms', read: (config) => config.health_timeout_ms },
    { label: 'nodes.unhealthy_threshold', read: (config) => config.unhealthy_threshold },
    { label: 'nodes.healthy_threshold', read: (config) => config.healthy_threshold },
    {
      label: 'serviceAuth.title',
      read: (config) => config.authentication.type,
      format: (value) =>
        serviceAuthOptions().find((option) => option.value === value)?.label ??
        t('serviceChanges.notConfigured'),
    },
    {
      label: 'serviceAuth.profile',
      read: (config) => config.authentication.profile_id,
      format: profileName,
    },
    { label: 'serviceAuth.header', read: (config) => config.authentication.header },
    { label: 'serviceAuth.endpoint', read: (config) => config.authentication.token_endpoint },
    {
      label: 'serviceAuth.clientAuth',
      read: (config) => config.authentication.client_authentication,
      format: (value) => {
        if (value === 'client_secret_basic') return 'HTTP Basic'
        if (value === 'client_secret_post') return t('serviceChanges.clientCredentialsInBody')
        return t('serviceChanges.notConfigured')
      },
    },
    {
      label: 'serviceAuth.scopes',
      read: (config) => sortedList(config.authentication.scopes),
    },
    {
      label: 'serviceAuth.tokenCidrs',
      read: (config) => sortedList(config.authentication.token_allow_cidrs),
    },
    {
      label: 'serviceAuth.identity',
      read: (config) => config.caller_identity.type,
      format: (value) =>
        callerIdentityOptions().find((option) => option.value === value)?.label ??
        t('serviceChanges.notConfigured'),
    },
    {
      label: 'serviceAuth.clientCertificateProfile',
      read: (config) => config.client_tls?.profile_id,
      format: profileName,
    },
    {
      label: 'serviceChanges.allowedCidrs',
      read: (config) => sortedList(config.allow_cidrs),
      format: (value) => String(value ?? t('common.unrestricted')),
    },
    { label: 'serviceChanges.healthCheckPath', read: (config) => config.health_path || undefined },
    {
      label: 'serviceChanges.consecutiveFailures',
      read: (config) => config.breaker_failures || undefined,
      format: inherited,
    },
    {
      label: 'serviceForm.circuitBreakerCooldown',
      read: (config) => config.breaker_cooldown_ms || undefined,
      format: (value) =>
        value ? milliseconds(Number(value)) : t('serviceChanges.platformDefault'),
    },
    ...limits.map(
      ([key, label]): Field => ({
        label,
        read: (config) => config.governance?.[key] || undefined,
        format: (value) =>
          value ? displayLimit(key, Number(value)) : t('serviceChanges.platformDefault'),
      }),
    ),
  ]

  function configuredValue(value: Value) {
    return String(value ?? t('serviceChanges.notConfigured'))
  }

  return fields.flatMap(({ label, read, format = configuredValue }) => {
    const before = current ? read(current) : undefined
    const after = read(next)
    return before === after
      ? []
      : [
          {
            key: label,
            label: t(label),
            before: current ? format(before) : undefined,
            after: format(after),
          },
        ]
  })
}
