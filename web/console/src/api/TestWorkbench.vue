<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Checkbox, Select, Textarea } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'

const props = defineProps<{ route: APIRoute }>()
const emit = defineEmits<{ close: [] }>()
const mode = ref<'simulate' | 'live'>('simulate')
const input = ref('{}')
const fixture = ref('')
const fixtureStatus = ref(200)
const liveConfirmation = ref(false)
const submitted = ref<unknown>()
const simulatedResponse = ref<{ status: number; body?: unknown }>()
const result = ref<{
  mode: string
  request_id: string
  upstream_request?: unknown
  upstream_response?: unknown
  response?: unknown
  validation?: { code: string; message: string; field?: string }
}>()
const selected = ref('public-response')
const { busy, error, run } = useAction()
const tabs = computed(() => [
  { id: 'public-input', label: 'Public input', value: submitted.value },
  { id: 'upstream-request', label: 'Upstream request', value: result.value?.upstream_request },
  { id: 'upstream-response', label: 'Upstream response', value: result.value?.upstream_response ?? simulatedResponse.value },
  { id: 'public-response', label: 'Public response', value: result.value?.response },
])
const activeView = computed(() => tabs.value.find((tab) => tab.id === selected.value))

function parse(raw: string, label: string) {
  try {
    return JSON.parse(raw) as unknown
  } catch {
    throw new Error(label + ' must contain valid JSON.')
  }
}

function test() {
  if (mode.value === 'live' && !liveConfirmation.value) return
  result.value = undefined
  submitted.value = undefined
  simulatedResponse.value = undefined
  selected.value = 'public-response'
  return run(async () => {
    const publicInput = parse(input.value, 'Public input')
    if (!publicInput || typeof publicInput !== 'object' || Array.isArray(publicInput))
      throw new Error('Public input must be a JSON object.')
    const publicFields = ['path', 'query', 'headers', 'body']
    if (Object.keys(publicInput).some((field) => !publicFields.includes(field)))
      throw new Error('Public input accepts only path, query, headers, and body.')
    const test = mode.value === 'live'
      ? { confirm_live: true }
      : { upstream_status: fixtureStatus.value, upstream_body: fixture.value.trim() ? parse(fixture.value, 'Upstream fixture') : undefined }
    submitted.value = publicInput
    if (mode.value === 'simulate') simulatedResponse.value = { status: fixtureStatus.value, body: test.upstream_body }
    result.value = await admin.send('apis/' + props.route.id + '/test', 'POST', { ...publicInput, ...test, mode: mode.value })
    liveConfirmation.value = false
  })
}
</script>

<template>
  <PageView :title="'Test ' + route.name" :description="route.method + ' ' + route.path">
    <template #actions><Button @click="emit('close')">Back to APIs</Button></template>
    <section class="panel padded">
      <form class="dialog-form" @submit.prevent="test">
        <div class="form-grid">
          <div style="display: grid; gap: 6px; font-size: 13px"><span>Test mode</span><Select v-model="mode" aria-label="Test mode" :options="[{label: 'Simulate with a JSON fixture', value: 'simulate'}, {label: 'Invoke the registered upstream', value: 'live'}]" /></div>
          <label v-if="mode === 'simulate'">Upstream fixture status<input v-model.number="fixtureStatus" type="number" min="200" max="599" required /></label>
        </div>
        <label>
          Public input (JSON)
          <Textarea v-model="input" :textarea-attrs="{ 'aria-label': 'Public input (JSON)', rows: 5, required: true, spellcheck: false }" />
          <small>Use path, query, headers, and body keys. Query and header values can be strings or arrays of strings.</small>
        </label>
        <label v-if="mode === 'simulate'">
          Upstream fixture (JSON)
          <Textarea v-model="fixture" :textarea-attrs="{ 'aria-label': 'Upstream fixture (JSON)', rows: 5, spellcheck: false }" />
        </label>
        <Checkbox v-else v-model="liveConfirmation">Confirm the configured upstream will receive a real {{ route.upstream_method }} request</Checkbox>
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <div><Button type="primary" html-type="submit" :loading="busy" :disabled="mode === 'live' && !liveConfirmation">{{ mode === 'live' ? 'Send live request' : 'Run simulation' }}</Button></div>
      </form>
    </section>
    <section v-if="result" class="panel padded">
      <div class="action-row"><h2>Test result</h2><code>{{ result.request_id }}</code></div>
      <p v-if="result.validation" class="error-notice" role="alert">
        {{ result.validation.code }} · {{ result.validation.message }}
        <code v-if="result.validation.field">{{ result.validation.field }}</code>
      </p>
      <div class="action-row result-views" role="group" aria-label="Test result views">
        <Button v-for="tab in tabs" :key="tab.id" :aria-pressed="selected === tab.id" :type="selected === tab.id ? 'primary' : 'outline'" @click="selected = tab.id">
          {{ tab.label }}
        </Button>
      </div>
      <template v-if="activeView">
        <pre v-if="activeView.value !== undefined" class="code-block">{{ JSON.stringify(activeView.value, null, 2) }}</pre>
        <p v-else>No {{ activeView.label.toLowerCase() }} available for this test.</p>
      </template>
    </section>
  </PageView>
</template>

<style scoped>
.live-confirm {
  display: flex;
  flex-direction: row;
  align-items: center;
  gap: 8px;
}
.result-views {
  margin-block: 12px;
}
</style>
