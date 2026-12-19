<script setup lang="ts">
import { IconPlus, IconDelete, IconDown } from '@arco-design/web-vue/es/icon'
import type { Expression } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { Button, Input, Textarea } from '@arco-design/web-vue'
import { nextTick, ref, toRaw, useId, watch } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
import { admin } from '../consoleAPI'
import { message, uiMessage } from '../../../shared/src/api'
import SchemaEditor from './SchemaEditor.vue'

const props = defineProps<{ condition?: boolean; fieldList?: string }>()
const expression = defineModel<Expression>({ required: true })
const checking = ref(false)
type Diagnosis = {
  output?: string
  diagnostic?: string
  references?: { alias: string; offset: number }[]
}
const diagnosis = ref<Diagnosis>()
const editor = ref<HTMLElement>()
function locate(alias: string, offset: number) {
  const area = editor.value?.querySelector('textarea')
  if (!area) return
  const start = Array.from(expression.value.code).slice(0, offset).join('').length
  area.focus()
  area.setSelectionRange(start, start + alias.length)
}
let checkId = 0
watch(
  expression,
  () => {
    diagnosis.value = undefined
    checking.value = false
    checkId++
  },
  { deep: true },
)
async function check() {
  const current = ++checkId
  checking.value = true
  try {
    const result = await admin.send<Diagnosis>('apis/expression-check', 'POST', {
      expression: expression.value,
      condition: !!props.condition,
    })
    if (current === checkId) diagnosis.value = result
  } catch (e) {
    if (current === checkId) diagnosis.value = { diagnostic: uiMessage(message(e)) }
  } finally {
    if (current === checkId) checking.value = false
  }
}
type ExpressionInput = Expression['inputs'][string]
const keys = new WeakMap<ExpressionInput, number>()
const newInputs = new WeakMap<ExpressionInput, { alias: string; initial: string }>()
let nextKey = 0
const pending = ref<string>()
const instanceID = useId()
const draftNames = ref<Record<number, string>>({})
const addButton = ref<InstanceType<typeof Button>>()
function inputKey(input: ExpressionInput) {
  const raw = toRaw(input)
  if (!keys.has(raw)) keys.set(raw, ++nextKey)
  return keys.get(raw)!
}
const expanded = ref(new Set<number>())
function toggle(input: ExpressionInput) {
  const key = inputKey(input)
  if (expanded.value.has(key)) expanded.value.delete(key)
  else expanded.value.add(key)
}
function add() {
  let n = 1
  while (expression.value.inputs['value' + n]) n++
  const alias = 'value' + n
  const input: ExpressionInput = { ref: '', schema: { type: 'string' } }
  newInputs.set(input, { alias, initial: JSON.stringify(input) })
  expression.value.inputs[alias] = input
  void nextTick(() =>
    document
      .querySelector<HTMLInputElement>(
        `[data-expression-instance="${instanceID}"][data-alias="${alias}"]`,
      )
      ?.select(),
  )
}
function invalidAlias(key: string, input: ExpressionInput) {
  const name = (draftNames.value[inputKey(input)] ?? key).trim()
  return (
    !/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) ||
    (name !== key && Object.hasOwn(expression.value.inputs, name))
  )
}
function setAlias(key: string, input: ExpressionInput, event: Event) {
  const element = event.target as HTMLInputElement
  draftNames.value[inputKey(input)] = element.value
  element.setCustomValidity(invalidAlias(key, input) ? t('expression.invalidAlias') : '')
}
function rename(key: string, input: ExpressionInput, event: Event) {
  const element = event.target as HTMLInputElement
  setAlias(key, input, event)
  if (invalidAlias(key, input)) return
  const name = element.value.trim()
  expression.value.inputs = Object.fromEntries(
    Object.entries(expression.value.inputs).map(([k, v]) => [k === key ? name : k, v]),
  )
  delete draftNames.value[inputKey(input)]
}
function submitAlias(key: string, input: ExpressionInput, event: KeyboardEvent) {
  if (event.isComposing) return
  rename(key, input, event)
  if (invalidAlias(key, input)) event.preventDefault()
}
watch(
  () => Object.keys(expression.value.inputs).join('\0'),
  () => {
    void nextTick(() => {
      for (const element of document.querySelectorAll<HTMLInputElement>(
        `[data-expression-instance="${instanceID}"]`,
      )) {
        const key = element.dataset.alias ?? ''
        const input = expression.value.inputs[key]
        if (input)
          element.setCustomValidity(invalidAlias(key, input) ? t('expression.invalidAlias') : '')
      }
    })
  },
)
function focusAdd() {
  void nextTick(() =>
    requestAnimationFrame(() => {
      if (document.activeElement === document.body)
        addButton.value?.$el?.focus({ preventScroll: true })
    }),
  )
}
function remove(alias: string, input: ExpressionInput, event: Event) {
  const initial = newInputs.get(toRaw(input))
  const invalid = (event.currentTarget as HTMLElement)
    .closest('.expression-input')
    ?.querySelector('textarea:invalid')
  const nameDraft = draftNames.value[inputKey(input)]
  if (
    initial &&
    initial.alias === alias &&
    initial.initial === JSON.stringify(input) &&
    (nameDraft === undefined || nameDraft === alias) &&
    !invalid
  ) {
    expanded.value.delete(inputKey(input))
    delete draftNames.value[inputKey(input)]
    delete expression.value.inputs[alias]
    focusAdd()
  } else pending.value = alias
}
function confirmRemove() {
  if (pending.value !== undefined) {
    const input = expression.value.inputs[pending.value]
    if (input) {
      expanded.value.delete(inputKey(input))
      delete draftNames.value[inputKey(input)]
    }
    delete expression.value.inputs[pending.value]
  }
  pending.value = undefined
  focusAdd()
}
</script>
<template>
  <div
    ref="editor"
    class="expression-editor"
  >
    <div class="code">
      <label
        ><span>CEL {{ t('expression.code') }}<i aria-hidden="true"> *</i></span>
        <Textarea
          v-model="expression.code"
          :placeholder="condition ? 'code == 0' : 'pageSize * (page - 1)'"
          :textarea-attrs="{ spellcheck: false, rows: 3, required: true }"
        />
      </label>
      <div class="action-row">
        <Button
          size="small"
          :disabled="!expression.code.trim()"
          :loading="checking"
          @click="check"
          >{{ t('drift.check') }}</Button
        >
        <span
          v-if="diagnosis?.output"
          role="status"
          >{{ t('drift.type', { type: diagnosis.output }) }}</span
        >
      </div>
      <div
        v-if="diagnosis?.output"
        class="references"
      >
        <Button
          v-for="(hit, i) in diagnosis.references"
          :key="hit.offset"
          size="mini"
          type="text"
          :aria-label="t('flow.locate', { name: hit.alias, index: i + 1 })"
          @click="locate(hit.alias, hit.offset)"
          >{{ hit.alias }} ← {{ expression.inputs[hit.alias]?.ref }} · {{ hit.offset + 1 }}</Button
        >
        <span
          v-for="unused in Object.keys(expression.inputs).filter(
            (key) => !diagnosis?.references?.some((hit) => hit.alias === key),
          )"
          :key="unused"
          class="muted"
          >{{ t('flow.unused', { name: unused }) }}</span
        >
      </div>
      <pre
        v-if="diagnosis?.diagnostic"
        role="alert"
        class="error-notice"
        style="white-space: pre-wrap; overflow-wrap: anywhere"
        >{{ diagnosis.diagnostic }}</pre
      >
      <span
        v-if="condition"
        class="muted"
        >{{ t('expression.booleanHint') }}</span
      >
    </div>
    <div class="variables">
      <div class="variable-heading">
        <h3>{{ t('expression.inputVariables') }}</h3>
        <Button
          type="text"
          size="small"
          ref="addButton"
          @click="add"
          ><template #icon><IconPlus /></template>{{ t('expression.add') }}</Button
        >
      </div>
      <span class="muted">{{ t('expression.help') }}</span>
      <div
        v-for="(input, alias) in expression.inputs"
        :key="inputKey(input)"
        class="expression-input"
      >
        <label
          ><span>{{ t('expression.alias') }}<i aria-hidden="true"> *</i></span
          ><Input
            :placeholder="t('forms.enterValue', { field: t('expression.alias') })"
            :model-value="draftNames[inputKey(input)] ?? alias"
            :input-attrs="{
              'data-expression-instance': instanceID,
              'data-alias': alias,
              'aria-invalid': invalidAlias(alias, input),
              'aria-describedby': invalidAlias(alias, input)
                ? `${instanceID}-${inputKey(input)}-error`
                : undefined,
              required: true,
            }"
            @input="(_, event) => setAlias(alias, input, event)"
            @blur="rename(alias, input, $event)"
            @keydown.enter="submitAlias(alias, input, $event)"
        /></label>
        <label
          ><span>{{ t('expression.field') }}<i aria-hidden="true"> *</i></span
          ><Input
            v-model="input.ref"
            :input-attrs="{ required: true, list: fieldList }"
            placeholder="body.page"
        /></label>
        <div class="input-type">
          <span>{{ t('expression.type') }}</span>
          <Button
            :aria-controls="`${instanceID}-type-${inputKey(input)}`"
            :aria-label="
              alias +
              ' · ' +
              t('expression.type') +
              ' · ' +
              (input.schema.reference?.key || input.schema.type)
            "
            :aria-expanded="expanded.has(inputKey(input))"
            @click="toggle(input)"
          >
            {{ input.schema.reference?.key || [input.schema.type].flat().join(' | ') }} <IconDown />
          </Button>
        </div>
        <Button
          type="text"
          status="danger"
          :title="t('expression.removeInput', { alias })"
          :aria-label="t('expression.removeInput', { alias })"
          @click="remove(alias, input, $event)"
          ><template #icon><IconDelete /></template
        ></Button>
        <p
          v-if="invalidAlias(alias, input)"
          :id="`${instanceID}-${inputKey(input)}-error`"
          role="alert"
        >
          {{ t('expression.invalidAlias') }}
        </p>
        <div
          class="type-editor"
          :id="`${instanceID}-type-${inputKey(input)}`"
          v-show="expanded.has(inputKey(input))"
          @reveal-field.capture="expanded.add(inputKey(input))"
          @invalid.capture="expanded.add(inputKey(input))"
        >
          <SchemaEditor
            inline
            :schema="input.schema"
            :label="t('expression.type')"
          />
        </div>
      </div>
    </div>
  </div>
  <Modal
    v-if="pending !== undefined"
    :title="t('expression.discardTitle')"
    :submit="t('expression.discardConfirm')"
    :busy="false"
    @close="pending = undefined"
    @submit="confirmRemove"
  >
    <p>{{ t('expression.discardWarning', { alias: pending }) }}</p>
  </Modal>
</template>
<style scoped>
.references {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  overflow: auto;
}
.expression-editor {
  container: expression / inline-size;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-auto-columns: minmax(0, 2.25fr);
  gap: 16px;
  align-items: start;
  min-width: 0;
  border-top: 1px solid var(--line);
  padding-top: 14px;
}
.code,
.variables,
.expression-input label,
.input-type {
  display: grid;
  gap: 6px;
  min-width: 0;
  align-content: start;
}
i {
  color: rgb(var(--danger-6));
  font-style: normal;
}
.code :deep(textarea) {
  font-family: ui-monospace, monospace;
  font-weight: 400;
  line-height: 1.6;
}
.variable-heading {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}
.expression-input {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr) minmax(130px, 0.8fr) auto;
  gap: 10px;
  align-items: end;
  padding-top: 8px;
}
.expression-input [role='alert'],
.type-editor {
  grid-column: 1/-1;
  min-width: 0;
}
.expression-input [role='alert'] {
  color: rgb(var(--danger-6));
  margin: 0;
}
.input-type button {
  justify-content: space-between;
  overflow: hidden;
  min-width: 0;
}
.input-type button[aria-expanded='true'] {
  background: var(--color-primary-light-1);
  color: rgb(var(--primary-6));
}
.input-type button[aria-expanded='true'] svg {
  transform: rotate(180deg);
}
.type-editor {
  border-block: 1px solid var(--line);
  padding: 12px 0;
}
@container expression (min-width:1050px) {
  .code {
    grid-column: 1;
    grid-row: 1;
    padding-right: 18px;
  }
  .variables {
    grid-column: 2;
    grid-row: 1;
    border-left: 1px solid var(--line);
    padding-left: 24px;
  }
}
@container expression (max-width:560px) {
  .expression-input {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .expression-input label {
    grid-column: 1/-1;
  }
}
</style>
