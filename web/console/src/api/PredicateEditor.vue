<script setup lang="ts">
import { locale, t } from '../../../shared/src/locale'
import { Select, Input } from '@arco-design/web-vue'
import type { Predicate } from '../../../shared/src/api'
import ExpressionEditor from './ExpressionEditor.vue'
import JSONValue from './JSONValue.vue'

import { ref } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
defineProps<{ label: string; field?: boolean }>()
const text = (zh: string, en: string) => (locale.value === 'zh-CN' ? zh : en)
const pending = ref<string>()
function apply(mode: string) {
  predicate.value =
    mode === 'none'
      ? undefined
      : mode === 'cel'
        ? { expression: { code: '', inputs: {} } }
        : { path: '', equals: true }
  pending.value = undefined
}
function change(mode: string) {
  if (predicate.value) pending.value = mode
  else apply(mode)
}
const predicate = defineModel<Predicate>()
</script>

<template>
  <div class="predicate">
    <div class="mode">
      <span>{{ label }}</span>
      <Select
        :aria-label="label"
        :model-value="!predicate ? 'none' : predicate.expression ? 'cel' : 'field'"
        @change="change(String($event))"
        :options="[
          {
            value: 'none',
            label: field
              ? text('始终返回', 'Always include')
              : text('仅判断 HTTP 状态码', 'HTTP status only'),
          },
          { value: 'field', label: text('响应字段等于指定值', 'Response field equals a value') },
          { value: 'cel', label: text('CEL 布尔表达式', 'Boolean CEL expression') },
        ]"
      />
    </div>
    <ExpressionEditor
      condition
      v-if="predicate?.expression"
      v-model="predicate.expression"
    />
    <div
      v-else-if="predicate"
      class="form-grid"
    >
      <label
        >{{ t('predicateEditor.relativePath')
        }}<Input
          v-model.trim="predicate.path"
          :input-attrs="{ 'aria-label': t('predicateEditor.relativePath'), required: true }"
          placeholder="status.code"
      /></label>
      <JSONValue
        v-model="predicate.equals"
        :label="t('predicateEditor.equalsJsonScalar')"
      />
    </div>
  </div>
  <Modal
    v-if="pending"
    :busy="false"
    :title="text('替换当前判断条件？', 'Replace current condition?')"
    :submit="t('projectionEditor.discardConfirm')"
    @close="pending = undefined"
    @submit="apply(pending)"
  >
    <p>
      {{
        text(
          '切换判断方式将清除已填写的条件和输入。',
          'Switching modes clears the existing condition and inputs.',
        )
      }}
    </p>
  </Modal>
</template>
<style scoped>
.predicate,
.mode {
  display: grid;
  gap: 8px;
  min-width: 0;
  max-width: 900px;
}
.mode {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
}
.mode .arco-select {
  max-width: 310px;
}
</style>
