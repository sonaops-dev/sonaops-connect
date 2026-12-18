<script setup lang="ts">
import type { Expression } from '../../../shared/src/api'
import { locale, t } from '../../../shared/src/locale'
import { Button, Input, Textarea } from '@arco-design/web-vue'
import { nextTick, ref, toRaw, useId, watch } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
import SchemaEditor from './SchemaEditor.vue'

defineProps<{ condition?: boolean }>()
const expression = defineModel<Expression>({ required: true })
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
function add() {
  let n = 1
  while (expression.value.inputs['value' + n]) n++
  const alias = 'value' + n
  const input: ExpressionInput = { ref: '', schema: { type: 'string' } }
  newInputs.set(input, { alias, initial: JSON.stringify(input) })
  expression.value.inputs[alias] = input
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
    delete draftNames.value[inputKey(input)]
    delete expression.value.inputs[alias]
    focusAdd()
  } else pending.value = alias
}
function confirmRemove() {
  if (pending.value !== undefined) {
    const input = expression.value.inputs[pending.value]
    if (input) delete draftNames.value[inputKey(input)]
    delete expression.value.inputs[pending.value]
  }
  pending.value = undefined
  focusAdd()
}
</script>
<template>
  <fieldset class="expression-editor">
    <legend>CEL</legend>
    <label
      >{{ t('expression.code')
      }}<Textarea
        v-model="expression.code"
        :placeholder="condition ? 'code == 0' : 'pageSize * (page - 1)'"
        :textarea-attrs="{ spellcheck: false }"
    /></label>
    <p class="muted">{{ t('expression.help') }}</p>
    <div
      v-for="(input, alias) in expression.inputs"
      :key="inputKey(input)"
      class="form-grid expression-input"
    >
      <label
        >{{ t('expression.alias')
        }}<Input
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
      <p
        v-if="invalidAlias(alias, input)"
        :id="`${instanceID}-${inputKey(input)}-error`"
        role="alert"
      >
        {{ t('expression.invalidAlias') }}
      </p>
      <label
        >{{ t('expression.field')
        }}<Input
          v-model="input.ref"
          placeholder="body.page"
      /></label>
      <SchemaEditor
        :schema="input.schema"
        :label="t('expression.type')"
      />
      <Button
        status="danger"
        type="text"
        :aria-label="t('expression.removeInput', { alias })"
        @click="remove(alias, input, $event)"
        >{{ t('common.remove') }}</Button
      >
    </div>
    <small v-if="condition">{{
      locale === 'zh-CN'
        ? '表达式须返回布尔值。返回 true 时满足条件。'
        : 'Return a boolean. The condition matches when true.'
    }}</small>
    <Button
      ref="addButton"
      style="justify-self: start"
      @click="add"
      >{{ t('expression.add') }}</Button
    >
  </fieldset>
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
.expression-editor {
  display: grid;
  gap: 10px;
}
</style>
