<script setup lang="ts">
import QuickValues from '../../../shared/src/QuickValues.vue'
import { computed, ref, watch } from 'vue'
import { Checkbox, Input, InputNumber, Select, Textarea } from '@arco-design/web-vue'
import Modal from '../../../shared/src/Modal.vue'
import { t } from '../../../shared/src/locale'
import { admin } from '../consoleAPI'
import type { APIRoute, TaskFileInput, TaskResultMode } from '../../../shared/src/api'
import type { GroupChoice, ServiceChoice } from '../consoleAPI'
import { useAction } from '../../../shared/src/pageData'
import { productLabel, servicesForGroup } from '../products'
const props = defineProps<{
  groups: GroupChoice[]
  services: ServiceChoice[]
  blocked?: boolean
  restricted?: boolean
}>()
const emit = defineEmits<{ close: []; created: [rows: APIRoute[]] }>()
const input = ref({
  name: '',
  key: '',
  group_id: props.groups[0]?.id || '',
  service_id: '',
  public_base_path: '/api/jobs',
  service_base_path: '/jobs',
  version: 'v1',
  recover_by_key: true,
  include_cancel: true,
  include_events: true,
  result_mode: 'resource' as TaskResultMode,
  result_format: 'json',
  status_retention_seconds: 86400,
  result_retention_seconds: 86400,
  key_retention_seconds: 86400,
  file_input: '' as TaskFileInput | '',
  request_media_types: 'application/octet-stream',
  max_upload_bytes: 16777216,
})
const validServices = computed(() =>
  servicesForGroup(props.groups, input.value.group_id, props.services)
    .filter(
      ({ enabled, published_config }) =>
        enabled &&
        published_config?.revision &&
        published_config?.caller_identity?.type === 'signed_jwt',
    )
    .map(({ id, name }) => ({ value: id, label: name })),
)
watch(
  () => input.value.group_id,
  () => {
    if (!validServices.value.some((service) => service.value === input.value.service_id))
      input.value.service_id = ''
  },
)
const missingContext = computed(
  () =>
    !props.groups.some(({ id }) => id === input.value.group_id) ||
    !validServices.value.some(({ value }) => value === input.value.service_id),
)
const initialInput = JSON.stringify(input.value)
function hasChanges() {
  return JSON.stringify(input.value) !== initialInput || !!plan.value
}
function dependencies() {
  return { group: input.value.group_id, service: input.value.service_id }
}
defineExpose({ hasChanges, dependencies })
const plan = ref<{ revision: string; apis: APIRoute[] }>()
const { busy, error, run } = useAction()
async function submit() {
  if (props.blocked || missingContext.value) return
  await run(async () => {
    const payload = {
      ...input.value,
      file_input: input.value.file_input || undefined,
      request_media_types:
        input.value.file_input === 'raw_sha256_atomic'
          ? input.value.request_media_types.split(/[\s,]+/).filter(Boolean)
          : undefined,
      max_upload_bytes:
        input.value.file_input === 'raw_sha256_atomic' ? input.value.max_upload_bytes : undefined,
      result_format: input.value.result_mode === 'resource' ? input.value.result_format : undefined,
      result_retention_seconds:
        input.value.result_mode === 'none' ? undefined : input.value.result_retention_seconds,
    }
    if (!plan.value) {
      plan.value = await admin.send('task-templates/plan', 'POST', payload)
      return
    }
    const rows = await admin.send<APIRoute[]>('task-templates', 'POST', {
      input: payload,
      revision: plan.value.revision,
    })
    emit('created', rows)
  })
}
</script>
<template>
  <Modal
    :visible="!restricted"
    :title="t('task.template')"
    :busy="busy"
    :submit-disabled="blocked || missingContext"
    :error="error"
    :submit="plan ? t('task.createDrafts') : t('workspace.preview')"
    wide
    @close="emit('close')"
    @submit="submit"
  >
    <p
      v-if="blocked"
      role="status"
    >
      {{ t('pageView.writeUnavailable') }}
    </p>
    <p>{{ t('task.boundary') }}</p>
    <template v-if="!plan">
      <label
        >{{ t('common.name')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('common.name') })"
          v-model="input.name"
          :input-attrs="{ 'aria-label': t('common.name'), required: true, maxlength: '100' }"
      /></label>
      <label
        >{{ t('task.key')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('task.key') })"
          v-model="input.key"
          :input-attrs="{
            'aria-label': t('task.key'),
            required: true,
            pattern: '[a-z][a-z0-9._\\-]{0,64}',
          }"
      /></label>
      <div class="control-field">
        {{ t('task.group')
        }}<Select
          v-model="input.group_id"
          :aria-label="t('task.group')"
          :placeholder="t('forms.enterValue', { field: t('task.group') })"
          :options="groups.map((group) => ({ value: group.id, label: productLabel(group) }))"
        />
      </div>
      <div class="control-field">
        {{ t('task.service')
        }}<Select
          v-model="input.service_id"
          :aria-label="t('task.service')"
          :placeholder="t('forms.enterValue', { field: t('task.service') })"
          :options="validServices"
        />
      </div>
      <label
        >{{ t('task.publicBase')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('task.publicBase') })"
          v-model="input.public_base_path"
          :input-attrs="{ 'aria-label': t('task.publicBase'), required: true }"
      /></label>
      <label
        >{{ t('task.serviceBase')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('task.serviceBase') })"
          v-model="input.service_base_path"
          :input-attrs="{ 'aria-label': t('task.serviceBase'), required: true }"
      /></label>
      <label>
        {{ t('task.version') }}
        <Input
          :placeholder="t('forms.enterValue', { field: t('task.version') })"
          v-model="input.version"
          :input-attrs="{
            'aria-label': t('task.version'),
            required: true,
            pattern: '[a-z][a-z0-9._\\-]{0,31}',
          }"
        />
      </label>
      <div class="control-field">
        {{ t('task.resultMode') }}
        <Select
          v-model="input.result_mode"
          :aria-label="t('task.resultMode')"
          :placeholder="t('forms.enterValue', { field: t('task.resultMode') })"
          :options="[
            { value: 'none', label: t('task.resultModeNone') },
            { value: 'inline', label: t('task.resultModeInline') },
            { value: 'resource', label: t('task.resultModeResource') },
          ]"
        />
      </div>
      <div class="control-field">
        {{ t('task.fileInput') }}
        <Select
          v-model="input.file_input"
          :aria-label="t('task.fileInput')"
          :placeholder="t('forms.enterValue', { field: t('task.fileInput') })"
          :options="[
            { value: '', label: t('task.ordinaryInput') },
            { value: 'reference', label: t('task.fileReference') },
            { value: 'raw_sha256_atomic', label: t('task.rawFile') },
          ]"
        />
      </div>
      <template v-if="input.file_input === 'raw_sha256_atomic'">
        <label
          >{{ t('raw.allowedMedia')
          }}<Textarea
            :placeholder="t('forms.enterValue', { field: t('raw.allowedMedia') })"
            v-model="input.request_media_types"
            :textarea-attrs="{ required: true }"
          />
        </label>
        <div>
          <label>
            {{ t('raw.maxBytes') }}
            <InputNumber
              :placeholder="t('forms.enterNumber')"
              v-model="input.max_upload_bytes"
              :precision="0"
              :min="1"
              :max="1073741824"
              :input-attrs="{ required: true }"
            /> </label
          ><QuickValues
            v-model="input.max_upload_bytes"
            kind="bytes"
            :label="t('raw.maxBytes')"
            :min="1"
            :max="1073741824"
          />
        </div>
      </template>
      <div
        class="control-field"
        v-if="input.result_mode === 'resource'"
      >
        {{ t('task.resultFormat')
        }}<Select
          v-model="input.result_format"
          :aria-label="t('task.resultFormat')"
          :placeholder="t('forms.enterValue', { field: t('task.resultFormat') })"
          :options="[
            { value: 'json', label: 'JSON' },
            { value: 'raw', label: 'PDF' },
          ]"
        />
      </div>
      <Checkbox v-model="input.recover_by_key">{{ t('task.includeLookup') }}</Checkbox>
      <Checkbox v-model="input.include_cancel">{{ t('task.includeCancel') }}</Checkbox>
      <Checkbox v-model="input.include_events">{{ t('task.includeEvents') }}</Checkbox>
      <div>
        <label>
          {{ t('task.statusRetention') }}
          <InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="input.status_retention_seconds"
            :precision="0"
            :min="input.recover_by_key ? input.key_retention_seconds || 60 : 1"
            :input-attrs="{ 'aria-label': t('task.statusRetention'), required: true }"
          /> </label
        ><QuickValues
          v-model="input.status_retention_seconds"
          kind="seconds"
          :label="t('task.statusRetention')"
          :min="input.recover_by_key ? input.key_retention_seconds || 60 : 1"
        />
      </div>
      <div v-if="input.result_mode !== 'none'">
        <label>
          {{ t('task.resultRetention') }}
          <InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="input.result_retention_seconds"
            :precision="0"
            :min="1"
            :max="input.result_mode === 'inline' ? input.status_retention_seconds : undefined"
            :input-attrs="{ 'aria-label': t('task.resultRetention'), required: true }"
          /> </label
        ><QuickValues
          v-model="input.result_retention_seconds"
          kind="seconds"
          :label="t('task.resultRetention')"
          :min="1"
          :max="input.result_mode === 'inline' ? input.status_retention_seconds : undefined"
        />
      </div>
      <div>
        <label>
          {{ t('task.keyRetention') }}
          <InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="input.key_retention_seconds"
            :precision="0"
            :min="60"
            :max="604800"
            :input-attrs="{ 'aria-label': t('task.keyRetention'), required: true }"
          /> </label
        ><QuickValues
          v-model="input.key_retention_seconds"
          kind="seconds"
          :label="t('task.keyRetention')"
          :min="60"
          :max="604800"
        />
      </div>
    </template>
    <template v-else>
      <p>{{ t('task.reviewDrafts') }}</p>
      <ul>
        <li
          v-for="row in plan.apis"
          :key="row.path + row.method"
        >
          <code>{{ row.method }} {{ row.path }}</code>
        </li>
      </ul>
      <button
        type="button"
        @click="plan = undefined"
      >
        {{ t('task.edit') }}
      </button>
    </template>
  </Modal>
</template>
