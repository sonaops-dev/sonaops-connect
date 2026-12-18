<script setup lang="ts">
import { Input, Select, Alert } from '@arco-design/web-vue'
import LimitField from '../../../shared/src/LimitField.vue'
import { t, locale } from '../../../shared/src/locale'
import type { RawBodySpec } from '../../../shared/src/api'
const props = defineProps<{ spec: RawBodySpec; response?: boolean }>()
const media = [
  'application/octet-stream',
  'application/pdf',
  'image/png',
  'image/jpeg',
  'text/csv',
  'application/zip',
]
</script>
<template>
  <div class="raw-editor">
    <Alert type="warning">{{
      response ? t('raw.responseBoundary') : t('raw.requestBoundary')
    }}</Alert>
    <div class="control-field">
      {{ t('raw.allowedMedia')
      }}<Select
        v-model="spec.media_types"
        allow-create
        allow-search
        multiple
        :options="media"
        :aria-label="t('raw.allowedMedia')"
        :placeholder="t('forms.enterValue', { field: t('raw.allowedMedia') })"
      />
    </div>
    <LimitField
      kind="bytes"
      :label="locale === 'zh-CN' ? '正文大小上限' : 'Body size limit'"
      v-model="spec.max_bytes"
      :min="1"
      :max="1073741824"
    />
    <label v-if="response"
      >{{ t('raw.filename')
      }}<Input
        :placeholder="t('forms.enterValue', { field: t('raw.filename') })"
        v-model="spec.filename"
        :max-length="120"
        :input-attrs="{ 'aria-label': t('raw.filename') }"
    /></label>
  </div>
</template>
<style scoped>
.raw-editor,
.raw-editor label {
  display: grid;
  gap: 8px;
}
</style>
