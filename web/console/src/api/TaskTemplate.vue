<script setup lang="ts">
import { ref } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
import { t } from '../../../shared/src/locale'
import { admin } from '../consoleAPI'
import type { APIRoute, TaskFileInput, TaskResultMode } from '../../../shared/src/api'
import type { Group, UpstreamChoice } from '../consoleAPI'
import { useAction } from '../../../shared/src/pageData'
const props = defineProps<{
  groups: Group[]
  upstreams: UpstreamChoice[]
  blocked?: boolean
  restricted?: boolean
}>()
const emit = defineEmits<{ close: []; created: [rows: APIRoute[]] }>()
const input = ref({
  name: '',
  key: '',
  group_id: props.groups[0]?.id || '',
  upstream_id: '',
  public_base_path: '/api/jobs',
  upstream_base_path: '/jobs',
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
const initialInput = JSON.stringify(input.value)
function hasChanges() {
  return JSON.stringify(input.value) !== initialInput || !!plan.value
}
function dependencies() {
  return { group: input.value.group_id, upstream: input.value.upstream_id }
}
defineExpose({ hasChanges, dependencies })
const plan = ref<{ revision: string; apis: APIRoute[] }>()
const { busy, error, run } = useAction()
async function submit() {
  if (props.blocked) return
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
    :submit-disabled="blocked"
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
        }}<input
          :placeholder="t('forms.enterValue', { field: t('common.name') })"
          v-model="input.name"
          :aria-label="t('common.name')"
          required
          maxlength="100"
      /></label>
      <label
        >{{ t('task.key')
        }}<input
          :placeholder="t('forms.enterValue', { field: t('task.key') })"
          v-model="input.key"
          :aria-label="t('task.key')"
          required
          pattern="[a-z][a-z0-9._\-]{0,64}"
      /></label>
      <label
        >{{ t('task.group')
        }}<select
          v-model="input.group_id"
          :aria-label="t('task.group')"
          required
        >
          <option
            v-for="group in groups"
            :key="group.id"
            :value="group.id"
          >
            {{ group.name }}
          </option>
        </select></label
      >
      <label
        >{{ t('task.upstream')
        }}<select
          v-model="input.upstream_id"
          :aria-label="t('task.upstream')"
          required
        >
          <option
            value=""
            disabled
          >
            -
          </option>
          <option
            v-for="upstream in upstreams.filter(
              (u) =>
                u.enabled &&
                u.published_config?.revision &&
                u.published_config?.caller_identity?.type === 'signed_jwt',
            )"
            :key="upstream.id"
            :value="upstream.id"
          >
            {{ upstream.name }}
          </option>
        </select></label
      >
      <label
        >{{ t('task.publicBase')
        }}<input
          :placeholder="t('forms.enterValue', { field: t('task.publicBase') })"
          v-model="input.public_base_path"
          :aria-label="t('task.publicBase')"
          required
      /></label>
      <label
        >{{ t('task.upstreamBase')
        }}<input
          :placeholder="t('forms.enterValue', { field: t('task.upstreamBase') })"
          v-model="input.upstream_base_path"
          :aria-label="t('task.upstreamBase')"
          required
      /></label>
      <label>
        {{ t('task.version') }}
        <input
          :placeholder="t('forms.enterValue', { field: t('task.version') })"
          v-model="input.version"
          :aria-label="t('task.version')"
          required
          pattern="[a-z][a-z0-9._\-]{0,31}"
        />
      </label>
      <label>
        {{ t('task.resultMode') }}
        <select
          v-model="input.result_mode"
          :aria-label="t('task.resultMode')"
        >
          <option value="none">{{ t('task.resultModeNone') }}</option>
          <option value="inline">{{ t('task.resultModeInline') }}</option>
          <option value="resource">{{ t('task.resultModeResource') }}</option>
        </select>
      </label>
      <label>
        {{ t('task.fileInput') }}
        <select v-model="input.file_input">
          <option value="">{{ t('task.ordinaryInput') }}</option>
          <option value="reference">{{ t('task.fileReference') }}</option>
          <option value="raw_sha256_atomic">{{ t('task.rawFile') }}</option>
        </select>
      </label>
      <template v-if="input.file_input === 'raw_sha256_atomic'">
        <label
          >{{ t('raw.allowedMedia')
          }}<textarea
            :placeholder="t('forms.enterValue', { field: t('raw.allowedMedia') })"
            v-model="input.request_media_types"
            required
          />
        </label>
        <label>
          {{ t('raw.maxBytes') }}
          <input
            :placeholder="t('forms.enterNumber')"
            v-model.number="input.max_upload_bytes"
            type="number"
            min="1"
            max="1073741824"
            required
          />
        </label>
      </template>
      <label v-if="input.result_mode === 'resource'"
        >{{ t('task.resultFormat')
        }}<select
          v-model="input.result_format"
          :aria-label="t('task.resultFormat')"
        >
          <option value="json">JSON</option>
          <option value="raw">PDF</option>
        </select></label
      >
      <label
        ><input
          v-model="input.recover_by_key"
          type="checkbox"
        />{{ t('task.includeLookup') }}</label
      >
      <label
        ><input
          v-model="input.include_cancel"
          type="checkbox"
        />{{ t('task.includeCancel') }}</label
      >
      <label
        ><input
          v-model="input.include_events"
          type="checkbox"
        />{{ t('task.includeEvents') }}</label
      >
      <label>
        {{ t('task.statusRetention') }}
        <input
          :placeholder="t('forms.enterNumber')"
          v-model.number="input.status_retention_seconds"
          :aria-label="t('task.statusRetention')"
          type="number"
          required
          :min="input.recover_by_key ? input.key_retention_seconds || 60 : 1"
          step="1"
        />
      </label>
      <label v-if="input.result_mode !== 'none'">
        {{ t('task.resultRetention') }}
        <input
          :placeholder="t('forms.enterNumber')"
          v-model.number="input.result_retention_seconds"
          :aria-label="t('task.resultRetention')"
          type="number"
          required
          min="1"
          :max="input.result_mode === 'inline' ? input.status_retention_seconds : undefined"
          step="1"
        />
      </label>
      <label>
        {{ t('task.keyRetention') }}
        <input
          :placeholder="t('forms.enterNumber')"
          v-model.number="input.key_retention_seconds"
          :aria-label="t('task.keyRetention')"
          type="number"
          required
          min="60"
          max="604800"
          step="1"
        />
      </label>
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
