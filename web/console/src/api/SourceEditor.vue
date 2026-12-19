<script setup lang="ts">
import { computed, ref } from 'vue'
import { t } from '../../../shared/src/locale'
import { Button, Input, Select } from '@arco-design/web-vue'
import type { Source } from '../../../shared/src/api'
import ExpressionEditor from './ExpressionEditor.vue'
import ConversionEditor from './ConversionEditor.vue'
import JSONValue from './JSONValue.vue'
import Modal from '../../../shared/src/Modal.vue'
import { hasInvalidSourceInput, hasSourceContent } from './sourceDraft'

const props = defineProps<{ source: Source; part?: boolean; fieldList?: string }>()
const kinds = computed<{ id: Source['kind']; label: string }[]>(() => [
  { id: 'public', label: t('sourceEditor.publicRequestField') },
  { id: 'fixed', label: t('sourceEditor.fixedJsonValue') },
  { id: 'context', label: t('sourceEditor.requestContext') },
  { id: 'credential', label: t('sourceEditor.upstreamIdentity') },
  { id: 'concat', label: t('sourceEditor.concatenate') },
  { id: 'expression', label: 'CEL' },
])
const context = ['application_id', 'developer_id', 'api_id', 'request_id', 'client_ip']
const editor = ref<HTMLElement>()
const pendingKind = ref<Source['kind']>()
const pendingPart = ref<number>()
const selectKey = ref(0)
const partKeys = new WeakMap<Source, number>()
let nextPartKey = 0
function partKey(source: Source) {
  if (!partKeys.has(source)) partKeys.set(source, ++nextPartKey)
  return partKeys.get(source)!
}
function requestKind(value: unknown) {
  if (
    typeof value !== 'string' ||
    !kinds.value.some((kind) => kind.id === value) ||
    value === props.source.kind
  )
    return
  if (hasSourceContent(props.source) || hasInvalidSourceInput(editor.value)) {
    selectKey.value++
    pendingKind.value = value as Source['kind']
  } else switchKind(value as Source['kind'])
}
function confirmKind() {
  if (!pendingKind.value) return
  switchKind(pendingKind.value)
  pendingKind.value = undefined
}
function removePart(index: number, event: MouseEvent) {
  const item = props.source.parts?.[index]
  if (!item) return
  const fieldset = (event.target as HTMLElement).closest('fieldset')
  if (hasSourceContent(item) || hasInvalidSourceInput(fieldset)) pendingPart.value = index
  else props.source.parts?.splice(index, 1)
}
function confirmRemovePart() {
  if (pendingPart.value === undefined) return
  props.source.parts?.splice(pendingPart.value, 1)
  pendingPart.value = undefined
}

function switchKind(kind: Source['kind']) {
  delete props.source.expression
  delete props.source.ref
  delete props.source.value
  delete props.source.parts
  delete props.source.conversion
  props.source.kind = kind
  if (kind === 'expression') props.source.expression = { code: '', inputs: {} }
  if (kind === 'context') props.source.ref = context[0]
  if (kind === 'credential') props.source.ref = 'upstream_identity'
  if (kind === 'concat') props.source.parts = [{ kind: 'public' }, { kind: 'fixed' }]
}
</script>

<template>
  <div
    ref="editor"
    class="source-editor"
  >
    <div class="form-grid">
      <div style="display: grid; gap: 6px; font-size: 13px">
        <span>{{ t('sourceEditor.source') }}</span
        ><Select
          :key="selectKey"
          :model-value="source.kind"
          :aria-label="t('sourceEditor.bindingSourceKind')"
          :options="
            kinds
              .filter((kind) => !part || !['credential', 'concat'].includes(kind.id))
              .map((kind) => ({ label: kind.label, value: kind.id }))
          "
          @change="requestKind"
        />
      </div>
      <label v-if="source.kind === 'public'"
        >{{ t('sourceEditor.publicField')
        }}<Input
          v-model.trim="source.ref"
          :input-attrs="{
            list: fieldList,
            'aria-label': t('sourceEditor.bindingSourceField'),
            required: true,
          }"
          placeholder="query.id"
      /></label>
      <JSONValue
        v-if="source.kind === 'fixed'"
        v-model="source.value"
        :label="t('sourceEditor.fixedValueJson')"
        required
      />
      <div
        v-if="source.kind === 'context'"
        style="display: grid; gap: 6px; font-size: 13px"
      >
        <span>{{ t('sourceEditor.contextValue') }}</span
        ><Select
          v-model="source.ref"
          :aria-label="t('sourceEditor.contextValue')"
          :placeholder="t('sourceEditor.selectAContextValue')"
          :options="context"
        />
      </div>
      <p
        v-if="source.kind === 'credential'"
        class="muted"
      >
        {{ t('sourceEditor.bindTheUpstreamIdentityToAnAllowedUpstream') }}
      </p>
      <ExpressionEditor
        v-if="source.kind === 'expression' && source.expression"
        v-model="source.expression"
        :field-list="fieldList"
      />
      <ConversionEditor
        v-if="!['credential', 'expression'].includes(source.kind)"
        v-model="source.conversion"
        :label="t('sourceEditor.sourceConversion')"
      />
    </div>
    <div
      v-if="source.kind === 'concat' && source.parts"
      class="source-editor"
    >
      <fieldset
        v-for="(item, index) in source.parts"
        :key="partKey(item)"
      >
        <legend>{{ t('sourceEditor.part') }} {{ index + 1 }}</legend>
        <SourceEditor
          :source="item"
          :field-list="fieldList"
          part
        />
        <Button
          type="text"
          status="danger"
          @click="removePart(index, $event)"
          >{{ t('sourceEditor.removePart') }}</Button
        >
      </fieldset>
      <Button
        size="small"
        @click="source.parts.push({ kind: 'fixed' })"
        >{{ t('sourceEditor.addPart') }}</Button
      >
    </div>
    <Modal
      v-if="pendingKind"
      :title="t('sourceChange.title')"
      :submit="t('sourceChange.confirm')"
      :busy="false"
      @close="pendingKind = undefined"
      @submit="confirmKind"
    >
      <p>{{ t('sourceChange.loss') }}</p>
    </Modal>
    <Modal
      v-if="pendingPart !== undefined"
      :title="t('sourceChange.removeTitle')"
      :submit="t('sourceChange.removeConfirm')"
      :busy="false"
      @close="pendingPart = undefined"
      @submit="confirmRemovePart"
    >
      <p>{{ t('sourceChange.removeLoss') }}</p>
    </Modal>
  </div>
</template>

<style scoped>
.source-editor {
  display: grid;
  gap: 10px;
}
</style>
