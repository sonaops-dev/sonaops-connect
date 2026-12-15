<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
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
const result = ref<{ status: number; requestID: string; ms: number; payload: string }>()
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
  <section class="panel">
    <EmptyState
      v-if="!catalog.length"
      title="No APIs to debug"
      detail="Published APIs appear here. Use an authorized application token to make a request."
    />
    <div v-else class="debug-grid">
      <form class="dialog-form" @submit.prevent="run">
        <h2>Request</h2>
        <label
          >API<select v-model="apiID" required aria-label="API">
            <option value="" disabled>Select a published API</option>
            <option v-for="item in catalog" :key="item.id" :value="item.id">
              {{ item.method }} {{ item.path }}
            </option>
          </select></label
        >
        <label
          >Bearer token<input
            v-model="token"
            type="password"
            autocomplete="off"
            spellcheck="false"
            required
          /><small>Use the Client Credentials grant to get a short-lived token for an authorized application.</small></label
        >
        <label v-for="parameter in placeholders" :key="parameter"
          >Path parameter {{ parameter }}<input v-model="parameters[parameter]" required
        /></label>
        <label>Query parameters<input v-model="query" placeholder="key=value&limit=10" /></label>
        <div v-for="(header, name) in route?.public_request.headers" :key="name" class="header-parameter">
          <label v-if="!header.required" class="send-header"><input v-model="sendHeaders[name]" type="checkbox" /> Include {{ name }}</label>
          <label v-if="header.required || sendHeaders[name]">{{ name }}<input v-model="headerValues[name]" /></label>
        </div>
        <label v-if="route?.public_request.body"
          >JSON body<textarea v-model="body" rows="6" spellcheck="false" placeholder="{}" :required="route.public_request.body_required"></textarea>
        </label>
        <div class="action-row">
          <Button type="primary" html-type="submit" :loading="busy" :disabled="!route">Send request</Button>
          <Button :disabled="!token" @click="token = ''">Clear token</Button>
        </div>
      </form>
      <div class="debug-response" aria-live="polite">
        <h2>Response</h2>
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <template v-else-if="result">
          <div class="action-row">
            <span class="pill" :class="result.status < 400 ? 'good' : 'danger'">HTTP {{ result.status }}</span
            ><span class="muted">{{ result.ms }} ms</span>
          </div>
          <p v-if="result.requestID">
            Request ID <code>{{ result.requestID }}</code>
          </p>
          <pre class="code-block">{{ result.payload || 'Empty response body' }}</pre>
        </template>
        <EmptyState v-else title="No response yet" detail="Send a request to see its HTTP status, request ID, and response body." />
      </div>
    </div>
  </section>
</template>

<style scoped>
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
  padding: 22px;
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
