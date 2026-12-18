<script setup lang="ts">
import { Checkbox, InputNumber, Button, Input, Select } from '@arco-design/web-vue'
import { computed, watch } from 'vue'
import type { APIRoute } from '../../../shared/src/api'
import LimitField from '../../../shared/src/LimitField.vue'
import { locale, t } from '../../../shared/src/locale'
import SchemaEditor from './SchemaEditor.vue'
import ProjectionEditor from './ProjectionEditor.vue'
const props = defineProps<{ route: APIRoute }>()
const records = computed(() => props.route.public_response.mode === 'records')
const safeGET = computed(
  () =>
    props.route.method === 'GET' &&
    props.route.upstream_method === 'GET' &&
    (!props.route.call_policy ||
      (props.route.call_policy.public_semantics === 'safe' &&
        props.route.call_policy.upstream_semantics === 'safe')),
)
const canResume = computed(
  () => !records.value && safeGET.value && props.route.stream_policy?.kind === 'subscription',
)
function changeResume(resume: 'none' | 'upstream_cursor') {
  const policy = props.route.stream_policy
  if (!policy) return
  policy.resume = resume
  if (resume === 'upstream_cursor') {
    props.route.call_policy ??= { public_semantics: 'safe', upstream_semantics: 'safe' }
    policy.cursor_retention_seconds ??= 3600
  } else delete policy.cursor_retention_seconds
}
watch(canResume, (available) => {
  if (!available && props.route.stream_policy?.resume === 'upstream_cursor') changeResume('none')
})
function changeCompletion(completion: 'eof' | 'record' | undefined) {
  const policy = props.route.stream_policy
  if (!policy) return
  policy.completion = completion
  if (completion !== 'record') {
    delete policy.terminal_field
    delete policy.terminal_value
  }
}
function changeLifecycle(kind: 'finite' | 'subscription') {
  const policy = props.route.stream_policy!
  policy.kind = kind
  if (records.value) {
    changeCompletion(kind === 'subscription' ? undefined : safeGET.value ? 'eof' : 'record')
    return
  }
  if (kind === 'subscription') {
    delete policy.completion_event
    policy.first_event_timeout_ms = 0
  } else {
    policy.completion_event = 'done'
    policy.first_event_timeout_ms = 30000
  }
}
function add() {
  const events = (props.route.public_response.events ??= {})
  let n = 1
  while (events['event' + n]) n++
  events['event' + n] = {
    from: '',
    schema: { type: 'object', properties: {} },
    mapping: { properties: {} },
  }
}
function rename(name: string, value: string) {
  const events = props.route.public_response.events!
  if (!value || (value !== name && events[value])) return
  props.route.public_response.events = Object.fromEntries(
    Object.entries(events).map(([k, v]) => [k === name ? value : k, v]),
  )
  if (props.route.stream_policy?.completion_event === name)
    props.route.stream_policy.completion_event = value
  if (props.route.stream_policy?.error_event === name) props.route.stream_policy.error_event = value
}
</script>
<template>
  <div
    v-if="route.stream_policy"
    class="stream-editor"
  >
    <div class="select-field">
      <span>{{ t('stream.kind') }}</span
      ><Select
        :model-value="route.stream_policy.kind"
        @change="(kind) => changeLifecycle(kind as 'finite' | 'subscription')"
        :options="[
          { value: 'finite', label: t('stream.finite') },
          { value: 'subscription', label: t('stream.subscription'), disabled: records && !safeGET },
        ]"
      />
    </div>
    <template v-if="records">
      <div
        v-if="route.stream_policy.kind === 'finite'"
        class="select-field"
      >
        <span>{{ t('stream.completion') }}</span>
        <Select
          :model-value="route.stream_policy.completion"
          :options="[
            { value: 'eof', label: t('stream.eofCompletion'), disabled: !safeGET },
            { value: 'record', label: t('stream.recordCompletion') },
          ]"
          @change="(value) => changeCompletion(value as 'eof' | 'record')"
        />
      </div>
      <template v-if="route.stream_policy.completion === 'record'">
        <label
          >{{ t('stream.terminalField')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('stream.terminalField') })"
            v-model="route.stream_policy.terminal_field"
        /></label>
        <label
          >{{ t('stream.terminalValue')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('stream.terminalValue') })"
            v-model="route.stream_policy.terminal_value"
        /></label>
      </template>
      <Checkbox v-model="route.stream_policy.emit_error_record">{{
        t('stream.emitErrorRecord')
      }}</Checkbox>
      <SchemaEditor
        v-if="route.public_response.schema"
        :schema="route.public_response.schema"
        :label="t('routeForm.dataSchema')"
      />
      <ProjectionEditor
        v-if="route.public_response.mapping"
        :projection="route.public_response.mapping"
        :label="t('routeForm.dataMapping')"
      />
    </template>
    <template v-else>
      <label v-if="route.stream_policy.kind === 'finite'"
        >{{ t('stream.completion')
        }}<Input
          v-model="route.stream_policy.completion_event"
          placeholder="done"
      /></label>
      <label
        >{{ t('stream.errorEvent')
        }}<Input
          v-model="route.stream_policy.error_event"
          placeholder="stream_error"
      /></label>
      <Checkbox
        v-if="canResume"
        :model-value="route.stream_policy.resume === 'upstream_cursor'"
        @update:model-value="changeResume($event === true ? 'upstream_cursor' : 'none')"
        >{{ t('stream.upstreamCursor') }}</Checkbox
      >
      <label v-if="route.stream_policy.resume === 'upstream_cursor'">
        {{ t('stream.cursorRetention') }}
        <InputNumber
          :placeholder="t('forms.enterNumber')"
          v-model="route.stream_policy.cursor_retention_seconds"
          :precision="0"
          :min="1"
          :max="31622400"
        />
      </label>
      <p class="muted">{{ t('stream.whitelist') }}</p>
      <fieldset
        v-for="(event, name) in route.public_response.events"
        :key="name"
        class="stream-editor"
      >
        <label
          >{{ t('stream.publicEvent')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('stream.publicEvent') })"
            :model-value="name"
            @change="(value) => rename(name, value)"
        /></label>
        <label
          >{{ t('stream.upstreamEvent')
          }}<Input
            v-model="event.from"
            placeholder="token"
        /></label>
        <SchemaEditor
          :schema="event.schema"
          :label="t('routeForm.dataSchema')"
        />
        <ProjectionEditor
          :projection="event.mapping"
          :label="t('routeForm.dataMapping')"
        />
        <Button
          type="text"
          status="danger"
          @click="delete route.public_response.events?.[name]"
          >{{ t('common.remove') }}</Button
        >
      </fieldset>
      <Button @click="add">{{ t('stream.addEvent') }}</Button>
    </template>
    <details>
      <summary>{{ t('routeForm.advancedSettings') }}</summary>
      <div class="form-grid">
        <LimitField
          v-if="!records && route.stream_policy.kind === 'finite'"
          v-model="route.stream_policy.first_event_timeout_ms"
          kind="time"
          :label="locale === 'zh-CN' ? '首条事件超时' : 'First event timeout'"
          :min="100"
          :max="300000"
        />
        <LimitField
          v-model="route.stream_policy.idle_timeout_ms"
          kind="time"
          :label="locale === 'zh-CN' ? '空闲超时' : 'Idle timeout'"
          :min="100"
          :max="300000"
        />
        <LimitField
          v-if="!records"
          v-model="route.stream_policy.heartbeat_interval_ms"
          kind="time"
          :label="locale === 'zh-CN' ? '心跳间隔' : 'Heartbeat interval'"
          :min="100"
          :max="Math.min(30000, route.stream_policy.idle_timeout_ms - 1)"
        />
        <LimitField
          v-model="route.stream_policy.max_duration_ms"
          kind="time"
          :label="locale === 'zh-CN' ? '最长持续时间' : 'Maximum duration'"
          :min="100"
          :max="3600000"
        />
        <LimitField
          v-model="route.stream_policy.max_event_bytes"
          kind="bytes"
          :label="locale === 'zh-CN' ? '单条大小上限' : 'Item size limit'"
          :min="64"
          :max="1048576"
        />
        <LimitField
          v-model="route.stream_policy.max_events"
          kind="count"
          :label="locale === 'zh-CN' ? '条数上限' : 'Item count limit'"
          :min="1"
          :max="1000000"
        />
        <LimitField
          v-model="route.stream_policy.max_bytes"
          kind="bytes"
          :label="locale === 'zh-CN' ? '总大小上限' : 'Total size limit'"
          :min="route.stream_policy.max_event_bytes"
          :max="1073741824"
        />
      </div>
    </details>
  </div>
</template>
<style scoped>
.select-field {
  display: grid;
  gap: 6px;
}
.stream-editor {
  display: grid;
  gap: 12px;
}
</style>
