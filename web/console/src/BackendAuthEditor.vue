<script setup lang="ts">
import { computed } from 'vue'
import { Select, Input, Textarea, Alert, Checkbox, FormItem } from '@arco-design/web-vue'
import { locale, t } from '../../shared/src/locale'
import type { UpstreamInput, AuthProfile, BackendAuthType } from './consoleAPI'
const props = defineProps<{ draft: UpstreamInput; profiles: AuthProfile[] }>()
const types = computed(() => [
  {
    value: 'signed_identity',
    label: locale.value === 'zh-CN' ? '签名身份 JWT' : 'Signed identity (JWT)',
  },
  { value: 'none', label: locale.value === 'zh-CN' ? '无 HTTP 认证' : 'No HTTP authentication' },
  { value: 'basic', label: 'HTTP Basic' },
  { value: 'bearer', label: 'Bearer Token' },
  { value: 'api_key', label: 'API Key' },
  {
    value: 'oauth2_client_credentials',
    label: locale.value === 'zh-CN' ? 'OAuth 2.0 客户端凭证' : 'OAuth 2.0 client credentials',
  },
])
function setType(value: unknown) {
  const type = String(value) as BackendAuthType
  props.draft.authentication = { type }
  if (type === 'signed_identity') props.draft.caller_identity = { type: 'signed_jwt' }
  if (type === 'api_key') props.draft.authentication.header = 'X-Api-Key'
  if (type === 'oauth2_client_credentials')
    props.draft.authentication.client_authentication = 'client_secret_basic'
}
const choices = computed(() =>
  props.profiles
    .filter((p) => p.kind === props.draft.authentication.type)
    .map((p) => ({ value: p.id, label: p.name + ' · ' + p.id, disabled: !p.enabled })),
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
  set: (value: boolean) => (props.draft.client_tls = value ? { profile_id: '' } : undefined),
})
</script>
<template>
  <section class="backend-auth">
    <header>
      <h3>{{ t('backendAuth.title') }}</h3>
      <p>{{ t('backendAuth.help') }}</p>
    </header>
    <div class="backend-auth-fields">
      <FormItem :label="t('backendAuth.title')">
        <Select
          :model-value="draft.authentication.type"
          :options="types"
          :aria-label="t('backendAuth.title')"
          @change="setType"
        />
      </FormItem>
      <FormItem :label="t('backendAuth.identity')">
        <Select
          v-model="draft.caller_identity.type"
          :disabled="draft.authentication.type === 'signed_identity'"
          :options="[
            {
              value: 'signed_jwt',
              label: locale === 'zh-CN' ? '传递签名身份 JWT' : 'Send signed JWT',
            },
            { value: 'none', label: locale === 'zh-CN' ? '不传递身份' : 'No caller identity' },
          ]"
          :aria-label="t('backendAuth.identity')"
        />
      </FormItem>
      <FormItem
        v-if="!['none', 'signed_identity'].includes(draft.authentication.type)"
        class="full"
        :label="t('backendAuth.profile')"
      >
        <Select
          v-model="draft.authentication.profile_id"
          allow-search
          :options="choices"
          :aria-label="t('backendAuth.profile')"
        />
      </FormItem>
      <FormItem
        v-if="draft.authentication.type === 'api_key'"
        :label="t('backendAuth.header')"
      >
        <Input
          v-model="draft.authentication.header"
          :placeholder="t('forms.enterValue', { field: t('backendAuth.header') })"
          :input-attrs="{ 'aria-label': t('backendAuth.header') }"
        />
      </FormItem>
      <template v-if="draft.authentication.type === 'oauth2_client_credentials'">
        <FormItem
          class="full"
          :label="t('backendAuth.endpoint')"
        >
          <Input
            v-model="draft.authentication.token_endpoint"
            :placeholder="t('forms.enterValue', { field: t('backendAuth.endpoint') })"
            :input-attrs="{ type: 'url', 'aria-label': t('backendAuth.endpoint') }"
          />
        </FormItem>
        <FormItem :label="t('backendAuth.clientAuth')">
          <Select
            v-model="draft.authentication.client_authentication"
            :options="['client_secret_basic', 'client_secret_post']"
            :aria-label="t('backendAuth.clientAuth')"
          />
        </FormItem>
        <FormItem :label="t('backendAuth.scopes')">
          <Input
            v-model="scopes"
            :input-attrs="{ 'aria-label': t('backendAuth.scopes') }"
          />
        </FormItem>
        <FormItem
          class="full"
          :label="t('backendAuth.tokenCidrs')"
        >
          <Textarea
            v-model="cidrs"
            :textarea-attrs="{ 'aria-label': t('backendAuth.tokenCidrs') }"
          />
        </FormItem>
      </template>
      <Checkbox
        class="full"
        v-model="mtls"
        >{{ t('backendAuth.tls') }}</Checkbox
      >
      <FormItem
        v-if="draft.client_tls"
        class="full"
        :label="t('backendAuth.clientCertificateProfile')"
      >
        <Select
          allow-search
          v-model="draft.client_tls.profile_id"
          :options="
            profiles
              .filter((p) => p.kind === 'client_certificate')
              .map((p) => ({ value: p.id, label: p.name }))
          "
          :aria-label="t('backendAuth.clientCertificateProfile')"
        />
      </FormItem>
    </div>
    <Alert v-if="mtls || !['none', 'signed_identity'].includes(draft.authentication.type)">
      {{ t('backendAuth.https') }}
    </Alert>
  </section>
</template>

<style scoped>
.backend-auth {
  display: grid;
  gap: 16px;
  padding-block-start: 20px;
  border-block-start: 1px solid var(--color-border-2);
}
.backend-auth h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}
.backend-auth header p {
  margin: 6px 0 0;
  color: var(--color-text-2);
}
.backend-auth-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 16px;
}
.backend-auth-fields > .full {
  grid-column: 1 / -1;
}
.backend-auth-fields :deep(.arco-form-item) {
  margin-bottom: 0;
}
@container (max-width: 470px) {
  .backend-auth-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
