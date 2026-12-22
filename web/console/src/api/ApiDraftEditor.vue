<script setup lang="ts">
import { toRef, watch } from 'vue'
import { Alert, Button, Input } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import CopyButton from '../../../shared/src/CopyButton.vue'
import type { APIRoute } from '../../../shared/src/api'
import RouteForm from '../RouteForm.vue'
import SuggestKey from '../SuggestKey.vue'
import type { GroupChoice, ServiceChoice } from '../consoleAPI'
import type { ManagementResponse } from '../managementAPI'
import type { ApiImportReview } from './useApiDraft'
import { useApiEditorFields } from './useApiEditorFields'

const props = defineProps<{
  apiId: string
  route: APIRoute
  bindings: { groups: GroupChoice[]; services: ServiceChoice[] }
  blocked: boolean
  invalidQuantity: boolean
  review?: ApiImportReview
  copyPreview?: Pick<
    ManagementResponse<'/apis/{id}/copy-preview', 'get'>,
    'source' | 'requires_review'
  >
}>()
const emit = defineEmits<{ save: [] }>()
const section = defineModel<string>('section', { required: true })
const { editorForm, invalidFields, focusField, validateEditor } = useApiEditorFields(
  toRef(() => props.route),
  section,
  toRef(() => props.invalidQuantity),
  toRef(() => props.copyPreview?.requires_review === true),
)
watch(
  () => props.route,
  () => {
    invalidFields.value = []
  },
  { flush: 'sync' },
)
defineExpose({ validate: () => validateEditor(props.route) })
</script>

<template>
  <Alert
    v-if="copyPreview"
    type="info"
    class="copy-source"
  >
    <p>
      {{
        t('workspace.copySource', {
          name: copyPreview.source.name,
          version: copyPreview.source.version ?? t('workspace.copySavedDraft'),
        })
      }}
      <code>{{ copyPreview.source.path }}</code>
    </p>
    <p>
      {{ t('workspace.copyRevision') }} <code>{{ copyPreview.source.revision }}</code>
    </p>
    <p>{{ t('workspace.copyPath') }}</p>
    <p v-if="copyPreview.requires_review">{{ t('workspace.copyReview') }}</p>
    <p v-if="!route.group_id || !route.service_id">{{ t('workspace.copyDependencies') }}</p>
  </Alert>
  <section
    v-if="review?.warnings.length"
    class="panel padded import-warnings"
  >
    <h2>{{ t('apIs.reviewImportedFields') }}</h2>
    <ul>
      <li
        v-for="warning in review.warnings"
        :key="warning"
      >
        {{ warning }}
      </li>
    </ul>
  </section>
  <form
    id="api-editor-form"
    ref="editorForm"
    class="dialog-form api-editor-form"
    :class="{ 'basic-info': section === 'api-base' }"
    novalidate
    @submit.prevent="emit('save')"
  >
    <section
      v-if="invalidFields.length"
      class="panel padded validation-summary"
      role="alert"
    >
      <h2>{{ t('forms.invalidFields') }}</h2>
      <ul>
        <li
          v-for="(item, index) in invalidFields"
          :key="index"
        >
          <Button
            type="text"
            @click="focusField(item)"
            >{{ item.label }}</Button
          >
        </li>
      </ul>
    </section>
    <RouteForm
      :api-id="apiId"
      :blocked="blocked"
      v-model:section="section"
      :invalid-sections="invalidFields.map((item) => item.section)"
      :route="route"
      :groups="bindings.groups"
      :services="bindings.services"
      :imported-response="review?.response"
      :imported-request="review?.request"
      :import-fixed="!!review"
    >
      <template #identity>
        <label
          >{{ t('apIs.stableApiKey')
          }}<span
            v-if="copyPreview"
            class="stable-key"
            >{{ t('workspace.copyGeneratedKey') }}</span
          ><span
            v-else-if="apiId"
            class="stable-key"
            ><code>{{ route.key }}</code
            ><CopyButton
              v-if="route.key"
              :value="route.key"
              :name="t('apIs.stableApiKey')" /></span
          ><Input
            v-else
            v-model="route.key"
            :max-length="80"
            placeholder="orders.get-detail"
            ><template #suffix
              ><SuggestKey
                v-model="route.key"
                :name="route.name"
                prefix="api" /></template></Input
        ></label>
      </template>
    </RouteForm>
  </form>
</template>

<style scoped>
.copy-source {
  margin-bottom: 16px;
  overflow-wrap: anywhere;
}
.copy-source p {
  margin-block: 0 4px;
}
.copy-source p:last-child {
  margin-bottom: 0;
}
.import-warnings {
  margin-bottom: 16px;
}
.import-warnings ul {
  padding-inline-start: 25px;
}
.validation-summary {
  border-inline-start: 3px solid rgb(var(--danger-6));
}
.validation-summary ul {
  margin-block: 8px 0;
  padding-inline-start: 20px;
}
.stable-key {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 32px;
  overflow-wrap: anywhere;
  color: var(--color-text-2);
}
.api-editor-form.basic-info {
  background: var(--color-bg-2);
  gap: 0;
}
.api-editor-form {
  min-width: 0;
}
.api-editor-form :is(input, textarea, button, [role='combobox']) {
  scroll-margin-block: 100px 16px;
}
</style>
