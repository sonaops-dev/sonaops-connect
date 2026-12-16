<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import { Button, Input, Textarea, Select, Alert, Tag } from '@arco-design/web-vue'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import { admin, type AuthProfile } from './consoleAPI'
import { t } from '../../shared/src/locale'
const props = defineProps<{ upstreamId: string }>()
defineEmits<{ close: [] }>()
const path = 'upstreams/' + props.upstreamId + '/auth-profiles'
const { data, busy, error, refresh } = usePageData(() => admin.list<AuthProfile>(path), [])
const { busy: saving, error: actionError, run } = useAction()
const name = ref(''),
  kind = ref('basic'),
  selectedID = ref(''),
  message = ref('')
const selected = computed(() => data.value.find((p) => p.id === selectedID.value))
const fields = ref<Record<string, string>>({})
const credentials = computed(() =>
  selected.value
    ? [
        ...(selected.value.pending_credential_id
          ? [{ id: selected.value.pending_credential_id, state: 'pending' }]
          : []),
        ...(selected.value.active_credential_id
          ? [{ id: selected.value.active_credential_id, state: 'active' }]
          : []),
      ]
    : [],
)
const fieldNames = computed(() =>
  selected.value?.kind === 'basic'
    ? ['username', 'password']
    : selected.value?.kind === 'oauth2_client_credentials'
      ? ['client_id', 'client_secret']
      : selected.value?.kind === 'client_certificate'
        ? ['certificate_pem', 'private_key_pem']
        : selected.value?.kind === 'bearer'
          ? ['token']
          : ['value'],
)
watch(selectedID, () => {
  fields.value = {}
  message.value = ''
})
onBeforeUnmount(() => {
  fields.value = {}
})
function create() {
  return run(async () => {
    const result = await admin.send<AuthProfile>(path, 'POST', {
      name: name.value,
      kind: kind.value,
    })
    name.value = ''
    await refresh()
    selectedID.value = result.id
  })
}
function stage() {
  const profile = selected.value
  if (!profile) return
  return run(async () => {
    try {
      await admin.send(path + '/' + profile.id + '/credentials', 'POST', {
        secret: { ...fields.value },
      })
      fields.value = {}
      await refresh()
      message.value = t('backendAuth.saved')
    } finally {
      fields.value = {}
    }
  })
}
function enable() {
  const p = selected.value
  if (!p) return
  return run(async () => {
    await admin.send(path + '/' + p.id, 'PATCH', { enabled: !p.enabled })
    await refresh()
  })
}
function control(id: string, action: string) {
  const profile = selected.value
  if (!profile) return
  return run(async () => {
    await admin.send(path + '/' + profile.id + '/credentials/' + id + '/' + action, 'POST', {})
    await refresh()
  })
}
</script>
<template>
  <Modal
    :title="t('backendAuth.profiles')"
    :busy="saving"
    :error="actionError || error"
    @close="$emit('close')"
    ><Alert>{{ t('backendAuth.secretHelp') }}</Alert>
    <div class="form-grid">
      <label
        >{{ t('common.name')
        }}<Input
          v-model="name"
          :input-attrs="{ 'aria-label': t('common.name') }"
      /></label>
      <div>
        <span>{{ t('backendAuth.kind') }}</span
        ><Select
          v-model="kind"
          :options="[
            'basic',
            'bearer',
            'api_key',
            'oauth2_client_credentials',
            'client_certificate',
          ]"
          :aria-label="t('backendAuth.kind')"
        />
      </div>
    </div>
    <Button
      :disabled="!name || saving"
      @click="create"
      >{{ t('backendAuth.createProfile') }}</Button
    >
    <div>
      <span>{{ t('backendAuth.profile') }}</span
      ><Select
        v-model="selectedID"
        :options="data.map((p) => ({ value: p.id, label: p.name + ' · ' + p.kind }))"
        :aria-label="t('backendAuth.profile')"
      />
    </div>
    <template v-if="selected"
      ><p>
        <code>{{ selected.id }}</code>
        <Tag>{{ selected.enabled ? t('common.enabled') : t('common.disabled') }}</Tag>
      </p>
      <Button
        :status="selected.enabled ? 'danger' : 'normal'"
        @click="enable"
        >{{
          selected.enabled ? t('backendAuth.disableProfile') : t('backendAuth.enableProfile')
        }}</Button
      >
      <div
        v-for="field in fieldNames"
        :key="field"
      >
        <label
          >{{ field
          }}<Textarea
            v-if="field.endsWith('_pem')"
            v-model="fields[field]"
            :textarea-attrs="{ 'aria-label': field, autocomplete: 'off', spellcheck: false }"
            :auto-size="{ minRows: 4, maxRows: 8 }" /><Input
            v-else
            v-model="fields[field]"
            :input-attrs="{
              'aria-label': field,
              type: ['username', 'client_id'].includes(field) ? 'text' : 'password',
              autocomplete: 'off',
              spellcheck: false,
            }"
        /></label>
      </div>
      <label v-if="selected.kind === 'client_certificate'"
        >ca_pem (optional)<Textarea
          v-model="fields.ca_pem"
          :textarea-attrs="{ 'aria-label': 'ca_pem', autocomplete: 'off' }" /></label
      ><Button
        :loading="saving"
        :disabled="fieldNames.some((f) => !fields[f])"
        @click="stage"
        >{{ t('backendAuth.addVersion') }}</Button
      >
      <p
        v-if="message"
        role="status"
      >
        {{ message }}
      </p>
      <section
        v-for="credential in credentials"
        :key="credential.id"
        class="action-row"
      >
        <code>{{ credential.id }}</code
        ><Tag>{{ credential.state }}</Tag
        ><Button
          v-if="credential.state === 'pending'"
          @click="control(credential.id, 'activate')"
          >{{ t('backendAuth.activate') }}</Button
        ><Button
          status="danger"
          @click="control(credential.id, 'revoke')"
          >{{ t('backendAuth.revoke') }}</Button
        >
      </section></template
    ></Modal
  >
</template>
