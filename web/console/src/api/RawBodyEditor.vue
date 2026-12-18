<script setup lang="ts">
import { Input, InputNumber, Alert } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import type { RawBodySpec } from '../../../shared/src/api'
const props = defineProps<{ spec: RawBodySpec; response?: boolean }>()
function media(event: Event) {
  props.spec.media_types = (event.target as HTMLTextAreaElement).value
    .split(/[\n,]/)
    .map((value) => value.trim())
    .filter(Boolean)
}
</script>
<template>
  <div class="raw-editor">
    <Alert type="warning">{{
      response ? t('raw.responseBoundary') : t('raw.requestBoundary')
    }}</Alert>
    <label
      >{{ t('raw.allowedMedia')
      }}<textarea
        :placeholder="t('forms.enterValue', { field: t('raw.allowedMedia') })"
        :value="spec.media_types.join('\n')"
        :aria-label="t('raw.allowedMedia')"
        rows="3"
        @change="media"
      />
    </label>
    <label
      >{{ t('raw.maxBytes')
      }}<InputNumber
        :placeholder="t('forms.enterNumber')"
        v-model="spec.max_bytes"
        :min="1"
        :max="1073741824"
        :aria-label="t('raw.maxBytes')"
    /></label>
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
