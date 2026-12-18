<script setup lang="ts">
import { computed } from 'vue'
import { Select, Input, Textarea, Alert, Checkbox } from '@arco-design/web-vue'
import { t } from '../../shared/src/locale'
import type { UpstreamInput, AuthProfile, BackendAuthType } from './consoleAPI'
const props = defineProps<{ draft: UpstreamInput; profiles: AuthProfile[] }>()
const types = ['signed_identity', 'none', 'basic', 'bearer', 'api_key', 'oauth2_client_credentials']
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
  <section class="panel padded">
    <h3>{{ t('backendAuth.title') }}</h3>
    <p>{{ t('backendAuth.help') }}</p>
    <div class="form-grid">
      <div>
        <span>{{ t('backendAuth.title') }}</span
        ><Select
          :model-value="draft.authentication.type"
          :options="types"
          :aria-label="t('backendAuth.title')"
          @change="setType"
        />
      </div>
      <div>
        <span>{{ t('backendAuth.identity') }}</span
        ><Select
          v-model="draft.caller_identity.type"
          :disabled="draft.authentication.type === 'signed_identity'"
          :options="['signed_jwt', 'none']"
          :aria-label="t('backendAuth.identity')"
        />
      </div>
      <div
        v-if="!['none', 'signed_identity'].includes(draft.authentication.type)"
        class="full"
      >
        <span>{{ t('backendAuth.profile') }}</span
        ><Select
          v-model="draft.authentication.profile_id"
          :options="choices"
          :aria-label="t('backendAuth.profile')"
        />
      </div>
      <label v-if="draft.authentication.type === 'api_key'"
        >{{ t('backendAuth.header')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('backendAuth.header') })"
          v-model="draft.authentication.header"
          :input-attrs="{ 'aria-label': t('backendAuth.header') }" /></label
      ><template v-if="draft.authentication.type === 'oauth2_client_credentials'"
        ><label class="full"
          >{{ t('backendAuth.endpoint')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('backendAuth.endpoint') })"
            v-model="draft.authentication.token_endpoint"
            :input-attrs="{ type: 'url', 'aria-label': t('backendAuth.endpoint') }"
        /></label>
        <div>
          <span>{{ t('backendAuth.clientAuth') }}</span
          ><Select
            v-model="draft.authentication.client_authentication"
            :options="['client_secret_basic', 'client_secret_post']"
            :aria-label="t('backendAuth.clientAuth')"
          />
        </div>
        <label
          >{{ t('backendAuth.scopes')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('backendAuth.scopes') })"
            v-model="scopes" /></label
        ><label class="full"
          >{{ t('backendAuth.tokenCidrs')
          }}<Textarea
            :placeholder="t('forms.enterValue', { field: t('backendAuth.tokenCidrs') })"
            v-model="cidrs" /></label></template
      ><Checkbox v-model="mtls">{{ t('backendAuth.tls') }}</Checkbox
      ><Select
        v-if="draft.client_tls"
        v-model="draft.client_tls.profile_id"
        :options="
          profiles
            .filter((p) => p.kind === 'client_certificate')
            .map((p) => ({ value: p.id, label: p.name }))
        "
        :aria-label="t('backendAuth.tls')"
      />
    </div>
    <Alert>{{ t('backendAuth.https') }}</Alert>
  </section>
</template>
