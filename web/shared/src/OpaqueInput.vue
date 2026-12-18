<script setup lang="ts">
import { Button, Input, Select, Textarea, Upload } from '@arco-design/web-vue'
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
</script>
<template>
  <div class="opaque-input">
    <div class="control-field">
      {{ t('raw.mediaType')
      }}<Select
        v-model="draft.mediaType"
        :aria-label="t('raw.mediaType')"
        :options="props.spec.media_types"
      />
    </div>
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
    <div
      class="control-field"
      v-else-if="!exactFile"
    >
      {{ t('raw.inputMode')
      }}<Select
        v-model="draft.mode"
        :aria-label="t('raw.inputMode')"
        :options="[
          { value: 'file', label: t('raw.file') },
          { value: 'text', label: t('raw.text') },
        ]"
      />
    </div>
    <div
      v-if="exactFile || draft.mode === 'file' || draft.mediaType === 'multipart/form-data'"
      class="opaque-file"
    >
      <Upload
        :file-list="[]"
        :auto-upload="false"
        :show-file-list="false"
        :limit="1"
        @change="(_, item) => (draft.file = item.file)"
      >
        <template #upload-button>
          <Button
            :aria-invalid="errorId ? true : undefined"
            :aria-describedby="errorId"
          >
            {{ t('raw.file') }}
          </Button>
        </template>
      </Upload>
      <span
        v-if="draft.file"
        role="status"
        >{{ draft.file.name }}</span
      >
    </div>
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
.opaque-input label,
.opaque-file {
  display: grid;
  gap: 8px;
}
.opaque-file {
  justify-items: start;
  overflow-wrap: anywhere;
}
.opaque-input {
  padding-block: 12px;
}
</style>
