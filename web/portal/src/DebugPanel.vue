<script setup lang="ts">
import { Alert, Button, Card, Checkbox, Form, FormItem, Input, InputPassword, Select, TabPane, Table, Tabs, Tag, Textarea } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import { message } from '../../shared/src/api'
import type { PublicAPI } from '../../shared/src/api'

const props = defineProps<{ catalog: PublicAPI[]; selected: string }>()
const apiID = ref(props.selected)
const route = computed(() => props.catalog.find((row) => row.id === apiID.value))
const parameters = ref<Record<string, string>>({})
const query = ref('')
const headerValues = ref<Record<string, string>>({})
const sendHeaders = ref<Record<string, boolean>>({})
const body = ref('')
const token = ref('')
const busy = ref(false)
const error = ref('')
const result = ref<{ status: number; requestID: string; ms: number; payload: string; headers: { name: string; value: string }[] }>()
const supportedHeaders = computed(() => Object.entries(route.value?.public_request.headers ?? {}).filter(([name]) => /^X-Api-Param-/i.test(name)))
const unsupportedHeaders = computed(() => Object.keys(route.value?.public_request.headers ?? {}).filter((name) => !/^X-Api-Param-/i.test(name)))
const placeholders = computed(() =>
  Array.from(route.value?.path.matchAll(/\{([-_A-Za-z0-9]+)\}/g) ?? [], (entry) => entry[1]),
)
watch(apiID, () => {
  parameters.value = {}
  query.value = ''
  headerValues.value = {}
  sendHeaders.value = {}
  body.value = ''
  result.value = undefined
  error.value = ''
})
watch(
  () => props.selected,
  (value) => {
    apiID.value = value
  },
)
async function run() {
  const active = route.value
  if (!active || busy.value) return
  error.value = ''
  result.value = undefined
  if (!token.value.trim()) { error.value = 'Enter a bearer token.'; return }
  if (active.public_request.body_required && !body.value.trim()) { error.value = 'Enter a JSON body.'; return }
  busy.value = true
  try {
    const path = active.path.replace(/\{([-_A-Za-z0-9]+)\}/g, (_match, key: string) => {
      const value = parameters.value[key]
      if (!value || value === '.' || value === '..' || /[/\\\x00\r\n]/.test(value))
        throw new Error('Enter a valid path parameter for ' + key)
      return encodeURIComponent(value)
    })
    if (!path.startsWith('/api/') || path.includes('\\') || path.split('/').some((part) => part === '.' || part === '..'))
      throw new Error('Invalid API path')
    const url = new URL(path, location.origin)
    if (url.origin !== location.origin || !url.pathname.startsWith('/api/'))
      throw new Error('Invalid API path')
    url.search = new URLSearchParams(query.value.trim()).toString()
    const headers = new Headers({ Accept: 'application/json', Authorization: 'Bearer ' + token.value.trim() })
    for (const [name, parameter] of Object.entries(active.public_request.headers ?? {})) {
      if (!/^X-Api-Param-/i.test(name)) continue
      if (parameter.required || sendHeaders.value[name]) headers.set(name, headerValues.value[name] ?? '')
    }
    let data: string | undefined
    if (active.public_request.body && body.value.trim()) {
      try {
        JSON.parse(body.value)
        data = body.value
      } catch {
        throw new Error('Request body must contain valid JSON')
      }
      headers.set('Content-Type', 'application/json')
    }
    const start = performance.now()
    const response = await fetch(url, {
      method: active.method,
      body: data,
      headers,
      credentials: 'same-origin',
      redirect: 'error',
      cache: 'no-store',
      signal: AbortSignal.timeout(15_000),
    })
    const payload = await response.text()
    let formatted = payload
    let requestID = response.headers.get('X-Request-Id') ?? ''
    try {
      const value = JSON.parse(payload)
      requestID ||= value?.request_id || ''
      formatted = JSON.stringify(value, null, 2)
    } catch {
      // A proxy error may be plain text. Keep it readable as text.
    }
    result.value = {
      status: response.status,
      requestID,
      payload: formatted,
      headers: [...response.headers.entries()].map(([name, value]) => ({ name, value })),
      ms: Math.round(performance.now() - start),
    }
  } catch (err) {
    error.value = message(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Card :bordered="false">
    <EmptyState v-if="!catalog.length" title="No APIs to debug" detail="Published APIs appear here. Use an authorized application token to make a request." />
    <div v-else class="debug-grid">
      <Form :model="{}" layout="vertical" @submit="run">
        <h2>Request</h2>
        <FormItem label="API" required>
          <Select v-model="apiID" :disabled="busy" aria-label="API" placeholder="Select a published API" :options="catalog.map(item => ({ value: item.id ?? '', label: item.method + ' ' + item.path }))" />
        </FormItem>
        <Tabs default-active-key="parameters" class="request-tabs">
          <TabPane key="parameters" title="Parameters">
            <FormItem v-for="parameter in placeholders" :key="parameter" :label="'Path parameter ' + parameter" required>
              <Input v-model="parameters[parameter]" :input-attrs="{ 'aria-label': 'Path parameter ' + parameter }" />
            </FormItem>
            <FormItem label="Query parameters"><Input v-model="query" placeholder="key=value&limit=10" :input-attrs="{ 'aria-label': 'Query parameters' }" /></FormItem>
          </TabPane>
          <TabPane key="headers" title="Headers">
            <Alert v-if="unsupportedHeaders.length" type="warning">The debugger cannot send these headers: {{ unsupportedHeaders.join(', ') }}.</Alert>
            <p v-if="!supportedHeaders.length" class="request-help">This API has no configurable request headers.</p>
            <div v-for="[name, header] in supportedHeaders" :key="name" class="header-parameter">
              <Checkbox v-if="!header.required" v-model="sendHeaders[name]">Include {{ name }}</Checkbox>
              <FormItem v-if="header.required || sendHeaders[name]" :label="String(name)" :required="header.required"><Input v-model="headerValues[name]" :input-attrs="{ 'aria-label': String(name) }" /></FormItem>
            </div>
          </TabPane>
          <TabPane key="body" title="Body">
            <FormItem v-if="route?.public_request.body" label="JSON body" :required="route.public_request.body_required">
              <Textarea v-model="body" :auto-size="{ minRows: 6 }" placeholder="{}" :textarea-attrs="{ 'aria-label': 'JSON body', spellcheck: false }" />
            </FormItem>
            <p v-else class="request-help">This API does not accept a request body.</p>
          </TabPane>
          <TabPane key="authentication" title="Authentication">
            <FormItem label="Bearer token" required help="Use the Client Credentials grant to get a short-lived token for an authorized application.">
              <InputPassword v-model="token" :input-attrs="{ 'aria-label': 'Bearer token', autocomplete: 'off' }" />
            </FormItem>
            <Button :disabled="!token" @click="token = ''">Clear token</Button>
          </TabPane>
        </Tabs>
        <div class="action-row"><Button type="primary" html-type="submit" :loading="busy" :disabled="!route">Send request</Button></div>
      </Form>
      <div class="debug-response" aria-live="polite">
        <h2>Response</h2>
        <Alert v-if="error" type="error" role="alert">{{ error }}</Alert>
        <template v-else-if="result">
          <div class="action-row"><Tag :color="result.status < 400 ? 'green' : 'red'">HTTP {{ result.status }}</Tag><span class="muted">{{ result.ms }} ms</span></div>
          <p v-if="result.requestID">Request ID <code>{{ result.requestID }}</code></p>
          <Tabs default-active-key="body">
            <TabPane key="body" title="Response body"><pre class="code-block">{{ result.payload || 'Empty response body' }}</pre></TabPane>
            <TabPane key="headers" title="Response headers">
              <Table v-if="result.headers.length" :data="result.headers" :columns="[{ title: 'Header', dataIndex: 'name' }, { title: 'Value', dataIndex: 'value' }]" row-key="name" :bordered="false" :pagination="false" size="small" />
              <p v-else>No response headers available.</p>
            </TabPane>
          </Tabs>
        </template>
        <EmptyState v-else title="No response yet" detail="Send a request to see its HTTP status, request ID, and response body." />
      </div>
    </div>
  </Card>
</template>

<style scoped>
.request-tabs { margin-bottom: 16px; }
.request-help { color: var(--color-text-2); }
.header-parameter {
  display: grid;
  gap: 6px;
}
.send-header {
  display: flex;
  align-items: center;
  flex-direction: row;
  gap: 8px;
}
.debug-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 24px;

}
.debug-response {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
}
.debug-response .code-block {
  max-height: 580px;
}
@media (max-width: 820px) {
  .debug-grid {
    grid-template-columns: 1fr;
  }
}
</style>
