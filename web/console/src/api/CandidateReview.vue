<script setup lang="ts">
import CandidateCoverage from './CandidateCoverage.vue'
import CaseHistory from './CaseHistory.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { useConsoleAccess } from '../access'
import { Button, Textarea, Input, Space, Popconfirm } from '@arco-design/web-vue'
import SecretInput from '../../../shared/src/SecretInput.vue'
import { t } from '../../../shared/src/locale'
import { timestamp, type ReviewablePlan, type TestEvidence } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
const props = defineProps<{ plan: ReviewablePlan; blocked?: boolean; externalAction?: boolean }>()
const revision = defineModel<string>()
const datasetPlaceholder = '{{id}}'
const samples = ref<Record<string, string>>({})
type CaseEvidence = Pick<TestEvidence, 'successful_case' | 'passed'> & { case_key: string }
type CaseResult = {
  rows?: { key: string; passed: boolean; validation?: string; mismatches?: string[] }[]
  passed: boolean
  actual?: unknown
  validation?: string
  mismatches?: string[]
  evidence: CaseEvidence
}
const results = ref<Record<string, CaseResult>>({})
const differences = ref(new Map<string, Map<string, string[]>>())
const cases = ref(new Map<string, Map<string, CaseEvidence>>())
const approvedSamples = ref<Record<string, Record<string, unknown>>>({})
const mock = ref<{ url: string; token: string; method: string; expires_at: string }>()
const comparisons = computed(() =>
  [
    ...(props.plan.changed?.filter((item) => item.compatibility) ?? []),
    ...(props.plan.api_versions ?? [])
      .filter((item) => item.previous_version && item.version !== item.previous_version)
      .map((item) => ({ id: item.api_id, name: item.name, compatibility: item.compatibility })),
  ].filter((item) => item.compatibility),
)
const classificationLabels = {
  compatible: 'review.compatible',
  review_required: 'review.required',
  unknown: 'review.unknown',
  breaking: 'review.breaking',
} as const
const { busy, error, run } = useAction()
function hasWork() {
  return (
    Object.values(samples.value).some((sample) => sample.trim()) || !!revision.value || !!mock.value
  )
}
function isBusy() {
  return busy.value
}
function getMock() {
  return mock.value
}
function clearMock() {
  mock.value = undefined
}
function failedCases(api: string) {
  return Array.from(cases.value.get(api)?.values() ?? [])
    .filter((entry) => !entry.passed)
    .map((entry) => entry.case_key)
}
function passedSuccess(api: string) {
  return Array.from(cases.value.get(api)?.values() ?? []).some(
    (entry) => entry.passed && entry.successful_case,
  )
}
const canReview = computed(
  () =>
    !props.blocked &&
    !revision.value &&
    props.plan.candidates.every(
      ({ api_id }) =>
        results.value[api_id]?.passed && passedSuccess(api_id) && !failedCases(api_id).length,
    ),
)
defineExpose({ hasWork, isBusy, getMock, clearMock, canReview, review })
watch([revision, () => props.plan.id], () => {
  mock.value = undefined
})
function sampleChanged(api: string) {
  revision.value = undefined
  delete results.value[api]
  delete approvedSamples.value[api]
}
type SavedCase = { case_key: string; generation: number; revision: string }
type Definition = {
  input: Record<string, unknown>
  fixture?: unknown
  expectation: { kind: 'validation_error' | 'exchange' }
}
const access = useConsoleAccess()
const keys = ref<Record<string, string>>({})
const library = ref<Record<string, SavedCase[]>>({})
const loaded = ref<Record<string, SavedCase>>({})
const unchanged = ref<Record<string, boolean>>({})
const path = (api: string) => 'apis/' + api + '/test-cases'
function keyFor(api: string) {
  const key = keys.value[api]?.trim()
  if (!key || !/^[a-z][a-z0-9._-]{0,79}$/.test(key)) throw new Error(t('review.invalidKey'))
  return key
}
function parse(api: string): Definition {
  let d
  try {
    d = JSON.parse(samples.value[api])
  } catch {
    throw new Error(t('review.inputRequired'))
  }
  if (!d?.input || !d.expectation?.kind) throw new Error(t('review.inputRequired'))
  return d
}
function edited(api: string) {
  unchanged.value[api] = false
  sampleChanged(api)
}
async function fetchCases(api: string) {
  const plan = props.plan.id
  const items = await admin.list<SavedCase>(path(api))
  if (plan === props.plan.id) library.value[api] = items
}
function refreshCases(api: string) {
  return run(() => fetchCases(api))
}
function loadCase(api: string, key: string) {
  return run(async () => {
    const plan = props.plan.id
    const item = await admin.get<SavedCase & { definition: Definition }>(path(api) + '/' + key)
    if (plan !== props.plan.id) return
    sampleChanged(api)
    loaded.value[api] = item
    unchanged.value[api] = true
    keys.value[api] = key
    samples.value[api] = JSON.stringify(item.definition, null, 2)
  })
}
function saveCase(api: string) {
  return run(async () => {
    const key = keyFor(api)
    const current = loaded.value[api]
    const plan = props.plan.id
    const saved = await admin.send<SavedCase>(path(api) + '/' + key, 'PUT', {
      generation: current?.case_key === key ? current.generation : 0,
      definition: parse(api),
    })
    if (plan !== props.plan.id) return
    cases.value.get(api)?.delete(key)
    differences.value.get(api)?.delete(key)
    loaded.value[api] = saved
    unchanged.value[api] = true
    sampleChanged(api)
    await fetchCases(api)
  }, t('review.saved'))
}
function archiveCase(api: string, item: SavedCase) {
  return run(async () => {
    const plan = props.plan.id
    await admin.send(path(api) + '/' + item.case_key, 'DELETE', { generation: item.generation })
    if (plan !== props.plan.id) return
    cases.value.get(api)?.delete(item.case_key)
    differences.value.get(api)?.delete(item.case_key)
    if (loaded.value[api]?.case_key === item.case_key) delete loaded.value[api]
    sampleChanged(api)
    await fetchCases(api)
  })
}
const replayed = ref<Record<string, boolean>>({})
type Assertion = NonNullable<ReviewablePlan['candidates'][number]['synthetic_cases']>[number]
function replay(api: string, item: Assertion) {
  if (props.blocked || busy.value) return
  revision.value = undefined
  return run(async () => {
    await execute(api, item.case_key, undefined, item.definition)
  })
}
async function execute(
  api: string,
  key: string,
  saved?: SavedCase,
  synthetic?: Assertion['definition'],
) {
  const source = saved
    ? { kind: 'revision', revision: saved.revision }
    : { kind: 'inline', definition: synthetic ?? parse(api) }
  const request = { api_id: api, case_key: key, source }
  const plan = props.plan.id
  const result = await admin.send<CaseResult>('change-sets/' + plan + '/test', 'POST', request)
  if (plan !== props.plan.id) return
  if (synthetic) replayed.value[api + '/' + key] = result.passed
  if (!cases.value.has(api)) cases.value.set(api, new Map())
  cases.value.get(api)!.set(key, result.evidence)
  if (!differences.value.has(api)) differences.value.set(api, new Map())
  differences.value.get(api)!.set(key, result.mismatches ?? [])
  results.value[api] = result
  if (result.passed && result.evidence.successful_case) approvedSamples.value[api] = request
}
function test(api: string) {
  if (props.blocked) return
  sampleChanged(api)
  return run(async () => {
    const key = keyFor(api)
    const current = loaded.value[api]
    await execute(api, key, unchanged.value[api] && current?.case_key === key ? current : undefined)
  })
}
function failedSaved(api: string) {
  const failed = new Set(failedCases(api))
  return library.value[api]?.filter((item) => failed.has(item.case_key)) ?? []
}
function testAll(api: string, failedOnly = false) {
  if (props.blocked) return
  sampleChanged(api)
  const plan = props.plan.id
  return run(async () => {
    for (const item of failedOnly ? failedSaved(api) : library.value[api]) {
      if (plan !== props.plan.id || props.blocked) return
      await execute(api, item.case_key, item)
    }
  })
}
watch(
  () => props.plan.id,
  () => {
    revision.value = undefined
    samples.value = {}
    keys.value = {}
    library.value = {}
    loaded.value = {}
    unchanged.value = {}
    results.value = {}
    approvedSamples.value = {}
    replayed.value = {}
    cases.value.clear()
    differences.value.clear()
  },
)
function issueMock(api: string) {
  if (props.blocked) return
  const reviewed = revision.value
  const sample = approvedSamples.value[api]
  if (!reviewed || !sample) return
  mock.value = undefined
  return run(async () => {
    const response = await admin.send<NonNullable<typeof mock.value>>(
      'change-sets/' + props.plan.id + '/mock',
      'POST',
      { review_revision: reviewed, samples: [sample] },
    )
    if (revision.value === reviewed) mock.value = response
  })
}
function review() {
  if (!canReview.value) return
  return run(async () => {
    const response = await admin.send<{ revision: string }>(
      'change-sets/' + props.plan.id + '/review',
      'POST',
      { revision: props.plan.revision },
    )
    revision.value = response.revision
  })
}
</script>
<template>
  <section class="candidate-review">
    <h3 v-if="plan.candidates.length">{{ t('review.title') }}</h3>
    <p v-if="plan.candidates.length">{{ t('review.help') }}</p>
    <section v-if="comparisons.length">
      <h4>{{ t('review.publicCompatibility') }}</h4>
      <details
        v-for="entry in comparisons"
        :key="entry.id"
      >
        <summary>
          {{ entry.name }} · {{ t(classificationLabels[entry.compatibility!.classification]) }}
        </summary>
        <ul>
          <li
            v-for="(finding, index) in entry.compatibility!.changes"
            :key="index"
          >
            <code>{{ finding.path }}</code> ·
            {{ t(classificationLabels[finding.classification]) }} · {{ finding.reason }}
          </li>
        </ul>
      </details>
    </section>
    <fieldset
      v-for="candidate in plan.candidates"
      :key="candidate.api_id"
      class="candidate-review"
    >
      <legend>{{ candidate.name }}</legend>
      <p>
        {{ t('bodyMode.request') }} · {{ t(`bodyMode.${candidate.definition.request_mode}`) }} /
        {{ t('bodyMode.response') }} · {{ t(`bodyMode.${candidate.definition.response_mode}`) }}
      </p>
      <p
        v-if="
          candidate.definition.response_mode !== 'transform' &&
          candidate.definition.public_response.format === 'json'
        "
        role="alert"
      >
        {{ t('bodyMode.public') }}
      </p>
      <template v-if="candidate.synthetic_cases?.length && access.can('apis:simulate')">
        <p>{{ t('apiBundles.assertions') }}</p>
        <Space
          v-for="item in candidate.synthetic_cases"
          :key="item.case_key"
          wrap
        >
          <code>{{ item.case_key }} · {{ item.definition.expectation.validation.field }}</code>
          <Button
            :disabled="busy || blocked"
            @click="replay(candidate.api_id, item)"
            >{{ t('apiBundles.replay') }}</Button
          >
          <span v-if="replayed[candidate.api_id + '/' + item.case_key] !== undefined">{{
            t(
              replayed[candidate.api_id + '/' + item.case_key]
                ? 'evidence.passed'
                : 'evidence.failed',
            )
          }}</span>
        </Space>
      </template>
      <CandidateCoverage
        v-if="access.can('apis:read') && access.can('apis:simulate')"
        :key="plan.id + candidate.api_id"
        :plan="plan.id"
        :api="candidate.api_id"
        :busy="busy"
      />
      <details>
        <summary>{{ t('review.definition') }}</summary>
        <pre class="code-block">{{ JSON.stringify(candidate.definition, null, 2) }}</pre>
      </details>
      <template
        v-if="
          !candidate.source_api_id &&
          access.can('apis:read', 'api', candidate.api_id) &&
          access.can('apis:simulate', 'api', candidate.api_id)
        "
      >
        <Space wrap>
          <Button
            :disabled="blocked || busy"
            @click="refreshCases(candidate.api_id)"
            >{{ t('review.library') }}</Button
          >
          <Button
            v-if="library[candidate.api_id]?.length"
            :disabled="blocked || busy"
            @click="testAll(candidate.api_id)"
            >{{ t('review.runAll') }}</Button
          >
          <Button
            v-if="failedSaved(candidate.api_id).length"
            :disabled="blocked || busy"
            @click="testAll(candidate.api_id, true)"
            >{{ t('review.retryFailed') }}</Button
          >
          <span v-if="library[candidate.api_id]?.length === 0">{{ t('review.emptyCases') }}</span>
        </Space>
        <Space
          v-for="item in library[candidate.api_id]"
          :key="item.case_key"
          wrap
        >
          <Popconfirm
            :disabled="!samples[candidate.api_id]?.trim()"
            :content="t('review.replace')"
            @ok="loadCase(candidate.api_id, item.case_key)"
          >
            <Button
              :disabled="blocked || busy"
              @click="
                !samples[candidate.api_id]?.trim() && loadCase(candidate.api_id, item.case_key)
              "
              >{{ item.case_key }} · #{{ item.generation }}</Button
            >
          </Popconfirm>
          <CaseHistory
            :key="plan.id + item.revision"
            :api="candidate.api_id"
            :case-key="item.case_key"
            :revision="item.revision"
            :blocked="blocked || busy"
          />
          <span v-if="cases.get(candidate.api_id)?.has(item.case_key)">{{
            t(
              cases.get(candidate.api_id)?.get(item.case_key)?.passed
                ? 'evidence.passed'
                : 'evidence.failed',
            )
          }}</span>
          <Popconfirm
            v-if="access.can('apis:write', 'api', candidate.api_id)"
            :content="t('review.archiveHint')"
            @ok="archiveCase(candidate.api_id, item)"
          >
            <Button
              :disabled="blocked || busy"
              status="danger"
              type="text"
              >{{ t('review.archive') }}</Button
            >
          </Popconfirm>
        </Space>
      </template>
      <label
        >{{ t('review.key')
        }}<Input
          v-model="keys[candidate.api_id]"
          placeholder="success"
          :disabled="blocked || busy"
          @input="edited(candidate.api_id)"
      /></label>
      <details>
        <summary>{{ t('review.dataset') }}</summary>
        <p>{{ t('review.datasetHint', { placeholder: datasetPlaceholder }) }}</p>
        <pre
          class="code-block"
          v-pre
        >
"dataset": [
  {"key":"one","values":{"id":"A"}},
  {"key":"two","values":{"id":"B"}}
]</pre
        >
      </details>
      <label
        >{{ t('review.sample')
        }}<Textarea
          v-model="samples[candidate.api_id]"
          :disabled="blocked || busy"
          :aria-label="t('review.sampleFor', { name: candidate.name })"
          placeholder='{"input":{"path":{},"query":{},"headers":{}},"fixture":{"status":200,"body":{}},"expectation":{"kind":"exchange","response":{"status":200,"code":"OK","data":null},"service":{"path":{},"query":{},"headers":{},"has_body":false}}}'
          :auto-size="{ minRows: 6 }"
          :textarea-attrs="{ spellcheck: false }"
          @input="edited(candidate.api_id)"
      /></label>
      <Popconfirm
        v-if="
          !candidate.source_api_id &&
          access.can('apis:write', 'api', candidate.api_id) &&
          access.can('apis:read', 'api', candidate.api_id) &&
          access.can('apis:simulate', 'api', candidate.api_id)
        "
        :content="t('review.saveHint')"
        @ok="saveCase(candidate.api_id)"
      >
        <Button :disabled="blocked || busy || !samples[candidate.api_id]?.trim()">{{
          t('review.saveCase')
        }}</Button>
      </Popconfirm>
      <Button
        :loading="busy"
        :disabled="blocked || !samples[candidate.api_id]?.trim()"
        @click="test(candidate.api_id)"
        >{{ t('review.test') }}</Button
      >
      <template
        v-for="[caseKey, paths] in differences.get(candidate.api_id)"
        :key="caseKey"
      >
        <p
          v-if="paths.length"
          class="error-notice"
        >
          {{ caseKey }} · {{ paths.join(', ') }}
        </p>
      </template>
      <template v-if="results[candidate.api_id]">
        <StatusText
          :status="results[candidate.api_id].passed ? 'success' : 'danger'"
          :text="results[candidate.api_id].passed ? t('evidence.passed') : t('evidence.failed')"
        />
        <p
          v-if="results[candidate.api_id].validation"
          class="error-notice"
        >
          {{ results[candidate.api_id].validation }}
        </p>
        <p
          v-for="row in results[candidate.api_id].rows"
          :key="row.key"
        >
          <StatusText
            :status="row.passed ? 'success' : 'danger'"
            :text="row.key + ' · ' + t(row.passed ? 'evidence.passed' : 'evidence.failed')"
          />
          {{ row.validation }} {{ row.mismatches?.join(', ') }}
        </p>
        <details v-if="results[candidate.api_id].actual">
          <summary>{{ t('review.actual') }}</summary>
          <pre class="code-block">{{
            JSON.stringify(results[candidate.api_id].actual, null, 2)
          }}</pre>
        </details>
      </template>
      <p
        v-if="failedCases(candidate.api_id).length"
        class="error-notice"
        role="status"
      >
        {{ t('apiTesting.failedCases', { cases: failedCases(candidate.api_id).join(', ') }) }}
      </p>
      <p
        v-else-if="results[candidate.api_id] && !passedSuccess(candidate.api_id)"
        role="status"
      >
        {{ t('apiTesting.successMissing') }}
      </p>
      <Button
        v-if="
          revision &&
          approvedSamples[candidate.api_id] &&
          candidate.definition.public_response.format !== 'raw'
        "
        :loading="busy"
        :disabled="blocked"
        @click="issueMock(candidate.api_id)"
        >{{ t('review.issueMock') }}</Button
      >
    </fieldset>
    <p
      v-if="error"
      class="error-notice"
      role="alert"
    >
      {{ error }}
    </p>
    <p v-if="revision">
      {{ t(plan.candidates.length ? 'review.confirmed' : 'review.impactReviewed') }}
    </p>
    <fieldset
      v-if="mock"
      class="candidate-review"
    >
      <legend>{{ t('review.mockCredential') }}</legend>
      <p>{{ t('review.mockUse', { expires: timestamp(mock.expires_at) }) }}</p>
      <code>{{ mock.method }} {{ mock.url }}</code>
      <SecretInput
        :model-value="mock.token"
        :name="t('review.mockCredential')"
        readonly
        :input-attrs="{ 'aria-label': t('review.mockCredential'), autocomplete: 'off' }"
      />
      <Button @click="mock = undefined">{{ t('common.close') }}</Button>
    </fieldset>
    <Button
      v-if="!externalAction && !revision"
      :loading="busy"
      :disabled="!canReview"
      @click="review"
      >{{ t(plan.candidates.length ? 'review.confirm' : 'review.impact') }}</Button
    >
  </section>
</template>
<style scoped>
.candidate-review {
  display: grid;
  gap: 12px;
  min-width: 0;
  justify-items: start;
}
.candidate-review > :is(section, fieldset, label, details, pre) {
  min-width: 0;
  width: 100%;
}
.candidate-review label {
  display: grid;
  gap: 8px;
}
.candidate-review fieldset {
  border: 0;
  border-top: 1px solid var(--color-border-2);
  padding: 12px 0 0;
  margin: 0;
}
.candidate-review summary {
  cursor: pointer;
}
.candidate-review:empty {
  display: none;
}
</style>
