import { displayLimit } from '../../shared/src/limitPresentation'
import { t } from '../../shared/src/locale'
import type { MessageKey } from '../../shared/src/locale'
import type { GovernanceLimits } from '../../shared/src/api'
import type { AuthProfile, UpstreamConfig } from './consoleAPI'
import { callerIdentityOptions, nodeAddress, upstreamAuthOptions } from './upstreamPresentation'

type Value = string | number | undefined
type Field = {
  label: MessageKey
  read: (config: UpstreamConfig) => Value
  format?: (value: Value) => string
}

function sortedList(values?: string[]) {
  return values?.length ? [...values].sort().join(', ') : undefined
}

export function profileLabel(profiles: AuthProfile[], id: string) {
  const name = profiles.find((profile) => profile.id === id)?.name
  if (!name) return t('upstreamChanges.profileUnavailable')
  return profiles.some((profile) => profile.id !== id && profile.name === name)
    ? name + ' · ' + id.slice(-6)
    : name
}
export function milliseconds(n: number) {
  return n % 1000 ? n + ' ms' : n / 1000 + ' s'
}
function inherited(value: Value) {
  return value ? String(value) : t('upstreamChanges.platformDefault')
}

const limits: [keyof GovernanceLimits, MessageKey][] = [
  ['application_rate_per_minute', 'governance.applicationRate'],
  ['api_rate_per_minute', 'governance.apiRate'],
  ['upstream_rate_per_minute', 'governance.upstreamRate'],
  ['instance_rate_per_minute', 'governance.instanceRate'],
  ['max_streams_per_application', 'settings.applicationStreams'],
  ['max_streams_per_api', 'settings.apiStreams'],
  ['max_streams_per_upstream', 'settings.upstreamStreams'],
  ['max_streams_per_instance', 'settings.instanceStreams'],
  ['rate_per_minute', 'apIs.rateLimit'],
  ['timeout_ms', 'governance.upstreamTimeoutCap'],
  ['max_stream_bytes', 'workspace.streamSize'],
  ['max_stream_duration_ms', 'workspace.streamDuration'],
]

export function upstreamChanges(
  current: UpstreamConfig | null,
  next: UpstreamConfig,
  profiles: AuthProfile[],
) {
  const profileName = (value: Value) =>
    value ? profileLabel(profiles, String(value)) : t('upstreamChanges.notConfigured')
  const fields: Field[] = [
    {
      label: 'upstreamForm.serviceAddress',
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
      label: 'backendAuth.title',
      read: (config) => config.authentication.type,
      format: (value) =>
        upstreamAuthOptions().find((option) => option.value === value)?.label ??
        t('upstreamChanges.notConfigured'),
    },
    {
      label: 'backendAuth.profile',
      read: (config) => config.authentication.profile_id,
      format: profileName,
    },
    { label: 'backendAuth.header', read: (config) => config.authentication.header },
    { label: 'backendAuth.endpoint', read: (config) => config.authentication.token_endpoint },
    {
      label: 'backendAuth.clientAuth',
      read: (config) => config.authentication.client_authentication,
      format: (value) => {
        if (value === 'client_secret_basic') return 'HTTP Basic'
        if (value === 'client_secret_post') return t('upstreamChanges.clientCredentialsInBody')
        return t('upstreamChanges.notConfigured')
      },
    },
    {
      label: 'backendAuth.scopes',
      read: (config) => sortedList(config.authentication.scopes),
    },
    {
      label: 'backendAuth.tokenCidrs',
      read: (config) => sortedList(config.authentication.token_allow_cidrs),
    },
    {
      label: 'backendAuth.identity',
      read: (config) => config.caller_identity.type,
      format: (value) =>
        callerIdentityOptions().find((option) => option.value === value)?.label ??
        t('upstreamChanges.notConfigured'),
    },
    {
      label: 'backendAuth.clientCertificateProfile',
      read: (config) => config.client_tls?.profile_id,
      format: profileName,
    },
    {
      label: 'upstreamChanges.allowedCidrs',
      read: (config) => sortedList(config.allow_cidrs),
      format: (value) => String(value ?? t('common.unrestricted')),
    },
    { label: 'upstreamChanges.healthCheckPath', read: (config) => config.health_path || undefined },
    {
      label: 'upstreamChanges.consecutiveFailures',
      read: (config) => config.breaker_failures || undefined,
      format: inherited,
    },
    {
      label: 'upstreamForm.circuitBreakerCooldown',
      read: (config) => config.breaker_cooldown_ms || undefined,
      format: (value) =>
        value ? milliseconds(Number(value)) : t('upstreamChanges.platformDefault'),
    },
    ...limits.map(
      ([key, label]): Field => ({
        label,
        read: (config) => config.governance?.[key] || undefined,
        format: (value) =>
          value ? displayLimit(key, Number(value)) : t('upstreamChanges.platformDefault'),
      }),
    ),
  ]

  function configuredValue(value: Value) {
    return String(value ?? t('upstreamChanges.notConfigured'))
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
