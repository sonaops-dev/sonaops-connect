<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { computed, ref, watch } from 'vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import { message } from '../../shared/src/api'
import type { APIRoute } from '../../shared/src/api'

const props = defineProps<{ catalog: APIRoute[]; selected: string }>()
const apiID = ref(props.selected)
const route = computed(() => props.catalog.find((row) => row.id === apiID.value))
const parameters = ref<Record<string, string>>({})
const query = ref('')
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
        throw new Error('请输入合法的路径参数 ' + key)
      return encodeURIComponent(value)
    })
    if (!path.startsWith('/openapi/') || path.includes('\\') || path.includes('..'))
      throw new Error('API 路径无效')
    const url = new URL(path, location.origin)
    if (url.origin !== location.origin || !url.pathname.startsWith('/openapi/'))
      throw new Error('API 路径无效')
    url.search = new URLSearchParams(query.value.trim()).toString()
    const headers = new Headers({ Accept: 'application/json', Authorization: 'Bearer ' + token.value.trim() })
    let data: string | undefined
    if (active.method !== 'GET' && body.value.trim()) {
      try {
        const value: unknown = JSON.parse(body.value)
        if (typeof value !== 'object' || value === null || Array.isArray(value)) throw new Error()
        data = JSON.stringify(value)
      } catch {
        throw new Error('请求体须为合法的 JSON 对象')
      }
      headers.set('Content-Type', 'application/json')
    }
    const start = performance.now()
    const response = await fetch(url, {
      method: active.method,
      body: data,
      headers,
      credentials: 'omit',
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
      title="没有可调试的 API"
      detail="API 发布后会出现在这里。使用已获授权的应用令牌发起请求。"
    />
    <div v-else class="debug-grid">
      <form class="dialog-form" @submit.prevent="run">
        <h2>请求</h2>
        <label
          >API<select v-model="apiID" required aria-label="API">
            <option value="" disabled>选择已发布 API</option>
            <option v-for="item in catalog" :key="item.id" :value="item.id">
              {{ item.method }} {{ item.path }}
            </option>
          </select></label
        >
        <label
          >Bearer 令牌<input
            v-model="token"
            type="password"
            autocomplete="off"
            spellcheck="false"
            required
          /><small>请使用经过授权的应用通过 Client Credentials 换发短期令牌。</small></label
        >
        <label v-for="parameter in placeholders" :key="parameter"
          >路径参数 {{ parameter }}<input v-model="parameters[parameter]" required
        /></label>
        <label>查询参数<input v-model="query" placeholder="key=value&limit=10" /></label>
        <label v-if="route && route.method !== 'GET'"
          >JSON 请求体<textarea v-model="body" rows="6" spellcheck="false" placeholder="{}"></textarea>
        </label>
        <div class="action-row">
          <Button type="primary" html-type="submit" :loading="busy" :disabled="!route">发送请求</Button>
          <Button :disabled="!token" @click="token = ''">清除令牌</Button>
        </div>
      </form>
      <div class="debug-response" aria-live="polite">
        <h2>响应</h2>
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <template v-else-if="result">
          <div class="action-row">
            <span class="pill" :class="result.status < 400 ? 'good' : 'danger'">HTTP {{ result.status }}</span
            ><span class="muted">{{ result.ms }} ms</span>
          </div>
          <p v-if="result.requestID">
            Request ID <code>{{ result.requestID }}</code>
          </p>
          <pre class="code-block">{{ result.payload || '响应体为空' }}</pre>
        </template>
        <EmptyState v-else title="等待请求" detail="发送后可查看 HTTP 状态、request_id 和响应体。" />
      </div>
    </div>
  </section>
</template>

<style scoped>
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
