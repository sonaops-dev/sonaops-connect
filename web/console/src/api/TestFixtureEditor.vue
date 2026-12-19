<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, InputNumber, Radio, RadioGroup, Select, Textarea } from '@arco-design/web-vue'
import type { APIRoute, Schema } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { testFixtureExample } from './testFixtureSamples'
import { useTestSchemaCatalog } from './testSchemaCatalog'
import { objectValue } from './testSchemaTools'

const props = defineProps<{
  route: APIRoute
  disabled?: boolean
  schemaCatalog?: Map<string, Schema>
}>()
const emit = defineEmits<{ customStatus: [edited: boolean] }>()
const fixture = defineModel<string | null>({ required: true })
const status = defineModel<number>('status', { required: true })
const scenario = defineModel<'success' | 'error' | 'custom'>('scenario', { required: true })
const error = ref('')
const events = computed(() => props.route.public_response.mode === 'events')
const records = computed(
  () => props.route.public_response.mode === 'records' && status.value === 200,
)
const successStatuses = computed(() =>
  props.route.outcome.success_statuses?.length ? props.route.outcome.success_statuses : [200],
)
const errors = computed(() => props.route.outcome.errors ?? [])
const errorStatuses = computed(() => [
  ...new Set([
    ...(props.route.outcome.error_statuses ?? []),
    ...errors.value.map((rule) => rule.upstream_status),
  ]),
])
const commonErrorStatuses = [400, 401, 403, 404, 409, 422, 429, 500, 502, 503, 504]
const jsonLabel = computed(() =>
  records.value
    ? t('stream.fixtureRecords')
    : events.value
      ? t('stream.fixtureEvents')
      : t('testWorkbench.upstreamFixtureJson'),
)
const statusOptions = computed(() => {
  const available =
    scenario.value === 'success'
      ? successStatuses.value
      : [...errorStatuses.value, ...commonErrorStatuses]
  const options = [...new Set(available)].sort((a, b) => a - b)
  return options.map((value) => {
    const matching =
      scenario.value === 'error'
        ? errors.value.filter((error) => error.upstream_status === value)
        : []
    const label = matching.length === 1 ? String(value) + ' · ' + matching[0].code : String(value)
    return { value, label }
  })
})
const resolve = useTestSchemaCatalog(
  () => [
    ...(props.route.public_response.schema ? [props.route.public_response.schema] : []),
    ...Object.values(props.route.public_response.events ?? {}).map((event) => event.schema),
  ],
  () => props.schemaCatalog,
)
const example = computed(() =>
  testFixtureExample(props.route, status.value, resolve, scenario.value === 'error'),
)
const fixtureText = computed(
  () =>
    fixture.value ??
    (example.value.data === undefined ? '' : JSON.stringify(example.value.data, null, 2)),
)
function setScenario(next: string | number | boolean) {
  if (next !== 'success' && next !== 'error' && next !== 'custom') return
  emit('customStatus', false)
  scenario.value = next
  if (next === 'success') status.value = successStatuses.value[0]
  if (next === 'error') status.value = errorStatuses.value[0] ?? 500
  error.value = ''
}

function setStatus(value: number) {
  if (!Number.isInteger(value)) return
  if (scenario.value === 'custom' && status.value !== value) emit('customStatus', true)
  status.value = value
  error.value = ''
}

function fillExample() {
  if (!example.value.available) return
  fixture.value = null
  error.value = ''
}

function updateFixture(text: string) {
  fixture.value = text
  error.value = ''
}

function parseFixture() {
  if (!Number.isInteger(status.value) || status.value < 200 || status.value > 599)
    throw new Error(t('testFixture.invalidStatus'))
  if (events.value && status.value !== 200) throw new Error(t('testFixture.eventsStatus'))
  if (props.route.public_response.raw) return undefined
  const text = fixtureText.value.trim()
  let value: unknown = undefined
  if (text) {
    try {
      value = JSON.parse(text) as unknown
    } catch {
      throw new Error(t('testWorkbench.invalidJson', { label: jsonLabel.value }))
    }
  }
  if (
    events.value &&
    (!Array.isArray(value) ||
      !value.length ||
      !value.every(
        (event) =>
          objectValue(event) && typeof event.event === 'string' && Object.hasOwn(event, 'data'),
      ))
  )
    throw new Error(t('stream.fixtureArray'))
  if (records.value && !Array.isArray(value)) throw new Error(t('stream.fixtureRecords'))
  return value
}

function validate() {
  try {
    const parsed = parseFixture()
    error.value = ''
    return parsed
  } catch (issue) {
    error.value = (issue as Error).message
    throw issue
  }
}
defineExpose({ validate, fixtureText })
</script>

<template>
  <fieldset class="fixture-panel">
    <legend>{{ t('testWorkbench.upstreamFixture') }}</legend>
    <small
      v-if="events"
      class="muted"
      >{{ t('testFixture.eventsStatus') }}</small
    >
    <div
      v-else
      class="action-row"
    >
      <RadioGroup
        :model-value="scenario"
        type="button"
        :disabled="disabled"
        @change="setScenario"
      >
        <Radio value="success">{{ t('testFixture.success') }}</Radio>
        <Radio value="error">{{ t('testFixture.error') }}</Radio>
        <Radio value="custom">{{ t('testFixture.custom') }}</Radio>
      </RadioGroup>
    </div>
    <div
      v-if="!events"
      class="fixture-status"
    >
      <span>{{ t('testWorkbench.upstreamFixtureStatus') }}</span>
      <InputNumber
        v-if="scenario === 'custom'"
        :model-value="status"
        :disabled="disabled"
        :min="200"
        :max="599"
        :precision="0"
        :input-attrs="{ 'aria-label': t('testWorkbench.upstreamFixtureStatus') }"
        @update:model-value="(value) => value !== undefined && setStatus(value)"
      />
      <Select
        v-else
        :model-value="status"
        :disabled="disabled"
        :aria-label="t('testWorkbench.upstreamFixtureStatus')"
        :options="statusOptions"
        @change="(value) => setStatus(Number(value))"
      />
    </div>
    <template v-if="!route.public_response.raw">
      <div
        v-if="example.available && fixture !== null"
        class="action-row"
      >
        <Button
          :disabled="disabled"
          size="small"
          @click="fillExample"
        >
          {{ t('testFixture.fillExample') }}
        </Button>
      </div>
      <label>
        {{ jsonLabel }}
        <Textarea
          :model-value="fixtureText"
          :disabled="disabled"
          :textarea-attrs="{ 'aria-label': jsonLabel, rows: 5, spellcheck: false }"
          @update:model-value="updateFixture"
        />
      </label>
      <small
        v-if="!example.available"
        class="muted"
        >{{ t('testFixture.manualExample') }}</small
      >
    </template>
    <slot v-else />
    <p
      v-if="error"
      class="error-notice"
      role="alert"
    >
      {{ error }}
    </p>
  </fieldset>
</template>

<style scoped>
.fixture-panel {
  display: grid;
  gap: 12px;
  margin: 0;
  min-width: 0;
  border: 1px solid var(--color-border-2);
  padding: 12px;
  border-radius: 4px;
}
.fixture-panel legend {
  padding: 0 4px;
}
.fixture-status {
  display: grid;
  gap: 8px;
  max-width: 320px;
  min-width: 0;
}
</style>
