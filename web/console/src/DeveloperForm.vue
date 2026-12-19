<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { FormItem, Input, RadioGroup, Textarea } from '@arco-design/web-vue'
import type { InputInstance } from '@arco-design/web-vue'
import { computed, nextTick, ref, useId, useTemplateRef } from 'vue'
import type { DeveloperIdentity } from './consoleAPI'
import { countCodePoints, sliceCodePoints } from '../../shared/src/displayText'

const props = defineProps<{ profile: DeveloperIdentity; disabled?: boolean }>()
const id = useId()
const nameField = useTemplateRef<InputInstance>('nameField')
const submitted = ref(false)
const missingName = computed(() => submitted.value && !props.profile.name.trim())

function validate() {
  submitted.value = true
  if (!missingName.value) return true
  void nextTick(() => nameField.value?.focus())
  return false
}

defineExpose({ validate })
</script>

<template>
  <div class="developer-fields">
    <FormItem
      :label="t('common.name')"
      :label-attrs="{ for: id + '-name' }"
      :validate-status="missingName ? 'error' : undefined"
      required
    >
      <Input
        ref="nameField"
        v-model.trim="profile.name"
        :disabled="disabled"
        :placeholder="
          profile.kind === 'organization'
            ? t('developerForm.organizationExample')
            : t('developerForm.individualExample')
        "
        :input-attrs="{
          id: id + '-name',
          required: true,
          'aria-invalid': missingName || undefined,
          'aria-describedby': missingName ? id + '-name-error' : undefined,
        }"
        :max-length="120"
        :word-length="countCodePoints"
        :word-slice="sliceCodePoints"
      />
      <template
        v-if="missingName"
        #help
        ><span
          :id="id + '-name-error'"
          role="alert"
          >{{ t('developerForm.nameRequired') }}</span
        ></template
      >
    </FormItem>
    <FormItem :label="t('common.type')">
      <RadioGroup
        v-model="profile.kind"
        :disabled="disabled"
        :aria-label="t('common.type')"
        :options="[
          { value: 'individual', label: t('developerDetails.individual') },
          { value: 'organization', label: t('developerDetails.organization') },
        ]"
      />
    </FormItem>
    <slot />
    <FormItem
      :label="t('developerForm.optionalNotes')"
      :label-attrs="{ for: id + '-notes' }"
      class="full"
    >
      <Textarea
        v-model.trim="profile.note"
        :disabled="disabled"
        :placeholder="t('developerForm.notesExample')"
        :auto-size="{ minRows: 2 }"
        :max-length="4000"
        :word-length="countCodePoints"
        :word-slice="sliceCodePoints"
        :textarea-attrs="{ id: id + '-notes', 'aria-label': t('common.notes') }"
      />
    </FormItem>
  </div>
</template>

<style scoped>
.developer-fields {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}
.developer-fields :deep(.arco-form-item) {
  margin: 0;
  min-width: 0;
}
.developer-fields :deep(.full) {
  grid-column: 1/-1;
}
@container dialog (min-width:600px) {
  .developer-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
