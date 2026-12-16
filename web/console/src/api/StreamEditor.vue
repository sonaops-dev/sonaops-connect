<script setup lang="ts">
import { Button, Input, Select } from '@arco-design/web-vue'
import type { APIRoute } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import SchemaEditor from './SchemaEditor.vue'
import ProjectionEditor from './ProjectionEditor.vue'
const props = defineProps<{route: APIRoute}>()
function changeLifecycle(kind:'finite'|'subscription') {
  const policy=props.route.stream_policy!
  policy.kind=kind
  if(kind==='subscription') {delete policy.completion_event;policy.first_event_timeout_ms=0}
  else {policy.completion_event='done';policy.first_event_timeout_ms=30000}
}
function add() {
  const events = props.route.public_response.events ??= {}
  let n = 1
  while (events['event' + n]) n++
  events['event' + n] = {from:'',schema:{type:'object',properties:{}},mapping:{properties:{}}}
}
function rename(name: string, value: string) {
  const events = props.route.public_response.events!
  if (!value || (value !== name && events[value])) return
  props.route.public_response.events = Object.fromEntries(Object.entries(events).map(([k,v])=>[k===name?value:k,v]))
  if (props.route.stream_policy?.completion_event === name) props.route.stream_policy.completion_event = value
  if (props.route.stream_policy?.error_event === name) props.route.stream_policy.error_event = value
}
</script>
<template>
  <div v-if="route.stream_policy" class="stream-editor">
    <div class="select-field"><span>{{ t('stream.kind') }}</span><Select  :model-value="route.stream_policy.kind" @change="kind=>changeLifecycle(kind as 'finite'|'subscription')" :options="[{value:'finite',label:t('stream.finite')},{value:'subscription',label:t('stream.subscription')}]" /></div>
    <label v-if="route.stream_policy.kind === 'finite'">{{ t('stream.completion') }}<Input v-model="route.stream_policy.completion_event" placeholder="done" /></label>
    <label>{{ t('stream.errorEvent') }}<Input v-model="route.stream_policy.error_event" placeholder="stream_error" /></label>
    <p class="muted">{{ t('stream.whitelist') }}</p>
    <fieldset v-for="(event,name) in route.public_response.events" :key="name" class="stream-editor">
      <label>{{ t('stream.publicEvent') }}<Input :model-value="name" @change="value => rename(name, value)" /></label>
      <label>{{ t('stream.upstreamEvent') }}<Input v-model="event.from" placeholder="token" /></label>
      <SchemaEditor :schema="event.schema" :label="t('routeForm.dataSchema')" />
      <ProjectionEditor :projection="event.mapping" :label="t('routeForm.dataMapping')" />
      <Button type="text" status="danger" @click="delete route.public_response.events?.[name]">{{ t('common.remove') }}</Button>
    </fieldset>
    <Button @click="add">{{ t('stream.addEvent') }}</Button>
    <details><summary>{{ t('routeForm.advancedSettings') }}</summary>
      <div class="form-grid">
        <label v-for="key in ['first_event_timeout_ms','idle_timeout_ms','heartbeat_interval_ms','max_duration_ms','max_event_bytes','max_events','max_bytes'] as const" :key="key">{{ key }}<input v-model.number="route.stream_policy[key]" type="number" :min="key === 'first_event_timeout_ms' ? 0 : 1" :disabled="key === 'first_event_timeout_ms' && route.stream_policy.kind === 'subscription'" /></label>
      </div>
    </details>
  </div>
</template>
<style scoped>.select-field{display:grid;gap:6px}.stream-editor {display:grid;gap:12px}</style>
