<script setup lang="ts">
import { computed } from 'vue'
import { profileLabel } from './serviceComparison'
import { Select, Input, Textarea, Alert, Checkbox, FormItem } from '@arco-design/web-vue'
import type { ServiceDraft } from './useServiceDraft'
import { t } from '../../shared/src/locale'
import type { AuthProfile, ServiceAuthType, ServiceAuthentication } from './consoleAPI'
import { callerIdentityOptions, serviceAuthOptions } from './servicePresentation'
const props = defineProps<{ draft: ServiceDraft; profiles: AuthProfile[]; editing?: boolean }>()
const types = computed(() =>
  serviceAuthOptions().filter(
    (option) => props.editing || option.value === 'none' || option.value === 'signed_identity',
  ),
)
const previousSettings = new Map<ServiceAuthType, ServiceAuthentication>()
let previousIdentity = props.draft.caller_identity
let previousTLS = props.draft.client_tls
const identities = computed(callerIdentityOptions)
function setType(value: unknown) {
  const type = String(value) as ServiceAuthType
  const current = props.draft.authentication
  if (type === current.type) return
  previousSettings.set(current.type, current)
  if (type === 'signed_identity') {
    previousIdentity = props.draft.caller_identity
    props.draft.caller_identity = { type: 'signed_jwt' }
  } else if (current.type === 'signed_identity') props.draft.caller_identity = previousIdentity
  const saved = previousSettings.get(type)
  props.draft.authentication = saved ?? { type }
  if (saved) return
  if (type === 'api_key') props.draft.authentication.header = 'X-Api-Key'
  if (type === 'oauth2_client_credentials')
    props.draft.authentication.client_authentication = 'client_secret_basic'
}
function profileOptions(kind: string, id?: string) {
  const options = props.profiles
    .filter((p) => p.kind === kind)
    .map((p) => ({ value: p.id, label: profileLabel(props.profiles, p.id), disabled: !p.enabled }))
  if (id && !options.some((p) => p.value === id))
    options.push({ value: id, label: t('serviceChanges.profileUnavailable'), disabled: true })
  return options
}
const choices = computed(() =>
  profileOptions(props.draft.authentication.type, props.draft.authentication.profile_id),
)
const certificates = computed(() =>
  profileOptions('client_certificate', props.draft.client_tls?.profile_id),
)
const scopes = computed({
  get: () => props.draft.authentication.scopes?.join(' ') ?? '',
  set: (value: string) => (props.draft.authentication.scopes = value.split(/\s+/).filter(Boolean)),
})
const cidrs = computed({
  get: () => props.draft.authentication.token_allow_cidrs?.join('\n') ?? '',
  set: (value: string) =>
    (props.draft.authentication.token_allow_cidrs = value.split(/[\s,]+/).filter(Boolean)),
})
const mtls = computed({
  get: () => !!props.draft.client_tls,
  set: (value: boolean) => {
    if (!value) previousTLS = props.draft.client_tls
    props.draft.client_tls = value ? (previousTLS ?? { profile_id: '' }) : undefined
  },
})
</script>
<template>
  <div class="service-auth">
    <header>
      <h2>{{ t('services.authenticationAndCredentials') }}</h2>
      <p>{{ t(editing ? 'serviceAuth.help' : 'serviceForm.afterRegistration') }}</p>
    </header>
    <div class="service-auth-fields">
      <FormItem :label="t('serviceAuth.title')">
        <Select
          :model-value="draft.authentication.type"
          :options="types"
          :aria-label="t('serviceAuth.title')"
          @change="setType"
        />
      </FormItem>
      <FormItem :label="t('serviceAuth.identity')">
        <Select
          v-model="draft.caller_identity.type"
          :disabled="draft.authentication.type === 'signed_identity'"
          :options="identities"
          :aria-label="t('serviceAuth.identity')"
        />
      </FormItem>
      <FormItem
        v-if="!['none', 'signed_identity'].includes(draft.authentication.type)"
        class="full"
        field="authentication.profile_id"
        required
        :rules="{ required: true, message: t('serviceForm.selectProfile') }"
        :label="t('serviceAuth.profile')"
      >
        <Select
          v-model="draft.authentication.profile_id"
          allow-search
          :options="choices"
          :placeholder="t('serviceForm.selectProfile')"
          :aria-label="t('serviceAuth.profile')"
        />
        <template
          v-if="!choices.some((p) => !p.disabled)"
          #extra
          >{{ t('serviceForm.noProfiles') }}</template
        >
      </FormItem>
      <FormItem
        v-if="draft.authentication.type === 'api_key'"
        field="authentication.header"
        required
        :rules="{
          required: true,
          message: t('forms.enterValue', { field: t('serviceAuth.header') }),
        }"
        :label="t('serviceAuth.header')"
      >
        <Input
          v-model="draft.authentication.header"
          :placeholder="t('forms.enterValue', { field: t('serviceAuth.header') })"
          :input-attrs="{ 'aria-label': t('serviceAuth.header') }"
        />
      </FormItem>
      <template v-if="draft.authentication.type === 'oauth2_client_credentials'">
        <FormItem
          class="full"
          field="authentication.token_endpoint"
          required
          :rules="{
            required: true,
            match: /^https:\/\//i,
            message: t('serviceForm.tokenEndpoint'),
          }"
          :label="t('serviceAuth.endpoint')"
        >
          <Input
            v-model="draft.authentication.token_endpoint"
            :placeholder="t('forms.enterValue', { field: t('serviceAuth.endpoint') })"
            :input-attrs="{ type: 'url', 'aria-label': t('serviceAuth.endpoint') }"
          />
        </FormItem>
        <FormItem :label="t('serviceAuth.clientAuth')">
          <Select
            v-model="draft.authentication.client_authentication"
            :options="[
              { label: 'HTTP Basic', value: 'client_secret_basic' },
              { label: t('serviceChanges.clientCredentialsInBody'), value: 'client_secret_post' },
            ]"
            :aria-label="t('serviceAuth.clientAuth')"
          />
        </FormItem>
        <FormItem :label="t('serviceAuth.scopes')">
          <Input
            v-model="scopes"
            :input-attrs="{ 'aria-label': t('serviceAuth.scopes') }"
          />
        </FormItem>
        <FormItem
          class="full"
          :label="t('serviceAuth.tokenCidrs')"
        >
          <Textarea
            v-model="cidrs"
            :textarea-attrs="{ 'aria-label': t('serviceAuth.tokenCidrs') }"
          />
        </FormItem>
      </template>
      <Checkbox
        v-if="editing"
        class="full"
        v-model="mtls"
        >{{ t('serviceAuth.tls') }}</Checkbox
      >
      <FormItem
        v-if="draft.client_tls"
        class="full"
        field="client_tls.profile_id"
        required
        :rules="{ required: true, message: t('serviceForm.selectProfile') }"
        :label="t('serviceAuth.clientCertificateProfile')"
      >
        <Select
          allow-search
          v-model="draft.client_tls.profile_id"
          :options="certificates"
          :placeholder="t('serviceForm.selectProfile')"
          :aria-label="t('serviceAuth.clientCertificateProfile')"
        />
        <template
          v-if="!certificates.some((p) => !p.disabled)"
          #extra
          >{{ t('serviceForm.noProfiles') }}</template
        >
      </FormItem>
    </div>
    <Alert v-if="mtls || !['none', 'signed_identity'].includes(draft.authentication.type)">
      {{ t('serviceAuth.https') }}
    </Alert>
  </div>
</template>

<style scoped>
.service-auth {
  display: grid;
  gap: 16px;
}
.service-auth header p {
  margin: 4px 0 0;
  color: var(--color-text-2);
}
.service-auth-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 16px;
}
.service-auth-fields > .full {
  grid-column: 1 / -1;
}
.service-auth-fields > .arco-form-item {
  margin-bottom: 0;
}
@container (max-width: 599px) {
  .service-auth-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
