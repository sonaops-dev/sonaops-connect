<script setup lang="ts">
import { t } from '../../shared/src/locale'
import type { MessageKey } from '../../shared/src/locale'
import { computed } from 'vue'
import type { GovernanceLimits } from '../../shared/src/api'
import type { AuthProfile, UpstreamConfig } from './consoleAPI'
import { callerIdentityOptions, upstreamAddress, upstreamAuthOptions } from './upstreamPresentation'

const props = defineProps<{
  current: UpstreamConfig | null
  next: UpstreamConfig
  nextLabel: string
  currentLabel: string
  profiles: AuthProfile[]
}>()

type Value = string | number | undefined
type Field = {
  label: MessageKey
  read: (config: UpstreamConfig) => Value
  format?: (value: Value) => string
}

function sortedList(values?: string[]) {
  return values?.length ? [...values].sort().join(', ') : undefined
}

function profileName(value: Value) {
  if (!value) return t('upstreamChanges.notConfigured')
  const name = props.profiles.find((profile) => profile.id === value)?.name
  if (name && props.profiles.filter((profile) => profile.name === name).length === 1) return name
  return name ? name + ' · ' + String(value).slice(-6) : t('upstreamChanges.profileUnavailable')
}

function inherited(value: Value) {
  return value ? String(value) : t('upstreamChanges.platformDefault')
}

const limits: [keyof GovernanceLimits, MessageKey, string?][] = [
  ['application_rate_per_minute', 'governance.applicationRate'],
  ['api_rate_per_minute', 'governance.apiRate'],
  ['upstream_rate_per_minute', 'governance.upstreamRate'],
  ['instance_rate_per_minute', 'governance.instanceRate'],
  ['max_streams_per_application', 'settings.applicationStreams'],
  ['max_streams_per_api', 'settings.apiStreams'],
  ['max_streams_per_upstream', 'settings.upstreamStreams'],
  ['max_streams_per_instance', 'settings.instanceStreams'],
  ['rate_per_minute', 'apIs.rateLimit'],
  ['timeout_ms', 'governance.upstreamTimeoutCap', ' ms'],
  ['max_stream_bytes', 'workspace.streamSize', ' B'],
  ['max_stream_duration_ms', 'workspace.streamDuration', ' ms'],
]

const fields: Field[] = [
  { label: 'upstreamForm.serviceAddress', read: upstreamAddress },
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
    read: (config) => config.breaker_failures,
    format: inherited,
  },
  {
    label: 'upstreamChanges.cooldownMs',
    read: (config) => config.breaker_cooldown_ms,
    format: inherited,
  },
  ...limits.map(
    ([key, label, unit = '']): Field => ({
      label,
      read: (config) => config.governance?.[key] || undefined,
      format: (value) => (value ? String(value) + unit : t('upstreamChanges.platformDefault')),
    }),
  ),
]

function configuredValue(value: Value) {
  return String(value ?? t('upstreamChanges.notConfigured'))
}

const changes = computed(() =>
  fields.flatMap(({ label, read, format = configuredValue }) => {
    const before = props.current ? read(props.current) : undefined
    const after = read(props.next)
    return before === after
      ? []
      : [
          {
            key: label,
            label: t(label),
            before: props.current ? format(before) : undefined,
            after: format(after),
          },
        ]
  }),
)
</script>

<template>
  <ul
    v-if="changes.length"
    class="upstream-changes"
  >
    <li
      v-for="change in changes"
      :key="change.key"
      class="change"
    >
      <strong>{{ change.label }}</strong>
      <dl class="change-values">
        <div v-if="change.before !== undefined">
          <dt>{{ currentLabel }}</dt>
          <dd>{{ change.before }}</dd>
        </div>
        <div class="change-proposed">
          <dt>{{ nextLabel }}</dt>
          <dd>{{ change.after }}</dd>
        </div>
      </dl>
    </li>
  </ul>
  <p
    v-else
    class="muted no-changes"
  >
    {{ t('upstreamChanges.noConfigurationDifferences') }}
  </p>
</template>

<style scoped>
.upstream-changes {
  padding: 0;
  margin: 0;
  list-style: none;
}
.change {
  display: grid;
  grid-template-columns: minmax(8rem, 1fr) minmax(0, 3fr);
  gap: 10px 20px;
  padding: 12px 0;
  overflow-wrap: anywhere;
}
.change + .change {
  border-top: 1px solid var(--line);
}
.change-values {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
  gap: 10px 20px;
  margin: 0;
}
.change-values dt {
  color: var(--color-text-2);
  font-size: 12px;
}
.change-values dd {
  margin: 3px 0 0;
  white-space: pre-wrap;
}
.change-proposed dd {
  font-weight: 600;
}
.no-changes {
  margin: 0;
}
@media (max-width: 760px) {
  .change {
    grid-template-columns: 1fr;
  }
}
</style>
