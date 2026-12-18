<script setup lang="ts">
import { Input, Select, Textarea } from '@arco-design/web-vue'
import { t } from './locale'
import type { RawBodySpec } from './api'
import type { OpaqueDraft } from './opaque'
const props = defineProps<{
  spec: RawBodySpec
  sample?: boolean
  exactFile?: boolean
  errorId?: string
}>()
const draft = defineModel<OpaqueDraft>({ required: true })
function chooseFile(event: Event) {
  draft.value.file = (event.target as HTMLInputElement).files?.[0]
}
</script>
<template>
  <div class="opaque-input">
    <label
      >{{ t('raw.mediaType')
      }}<Select
        v-model="draft.mediaType"
        :aria-label="t('raw.mediaType')"
        :options="props.spec.media_types"
    /></label>
    <label v-if="exactFile && draft.mediaType === 'multipart/form-data'">
      {{ t('raw.boundary') }}
      <Input
        :placeholder="t('forms.enterValue', { field: t('raw.boundary') })"
        v-model="draft.boundary"
        :max-length="70"
      />
    </label>
    <template v-else-if="!exactFile && draft.mediaType === 'multipart/form-data'">
      <label
        >{{ t('raw.fileField')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('raw.fileField') })"
          v-model="draft.fieldName"
          :input-attrs="{ 'aria-label': t('raw.fileField') }"
      /></label>
      <label
        >{{ t('raw.formFields')
        }}<Textarea
          v-model="draft.text"
          :max-length="65536"
          :textarea-attrs="{ 'aria-label': t('raw.formFields') }"
          placeholder="name=value&amp;enabled=false"
      /></label>
    </template>
    <label v-else-if="!exactFile"
      >{{ t('raw.inputMode')
      }}<Select
        v-model="draft.mode"
        :aria-label="t('raw.inputMode')"
        :options="[
          { value: 'file', label: t('raw.file') },
          { value: 'text', label: t('raw.text') },
        ]"
    /></label>
    <label v-if="exactFile || draft.mode === 'file' || draft.mediaType === 'multipart/form-data'"
      >{{ t('raw.file')
      }}<input
        type="file"
        :aria-label="t('raw.file')"
        :aria-invalid="errorId ? true : undefined"
        :aria-describedby="errorId"
        @change="chooseFile"
    /></label>
    <label v-else
      >{{ t('raw.body')
      }}<Textarea
        :placeholder="t('forms.enterValue', { field: t('raw.body') })"
        v-model="draft.text"
        :max-length="65536"
        :textarea-attrs="{
          'aria-label': t('raw.body'),
          spellcheck: false,
          'aria-invalid': errorId ? true : undefined,
          'aria-describedby': errorId,
        }"
    /></label>
    <small>{{
      exactFile
        ? t('task.rawFileHelp')
        : sample
          ? t('raw.sampleHelp')
          : t('raw.uploadLimit', { bytes: spec.max_bytes })
    }}</small>
  </div>
</template>
<style scoped>
.opaque-input,
.opaque-input label {
  display: grid;
  gap: 8px;
}
.opaque-input {
  padding-block: 12px;
}
</style>
