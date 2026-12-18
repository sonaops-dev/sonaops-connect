<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { FormItem, Input, Select, Textarea } from '@arco-design/web-vue'
import type { InputInstance } from '@arco-design/web-vue'
import { computed, nextTick, ref, useId, useTemplateRef } from 'vue'
import type { DeveloperIdentity } from './consoleAPI'
import { countCodePoints, sliceCodePoints } from './developerText'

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
  <div class="form-grid">
    <FormItem
      :label="t('common.type')"
      :label-attrs="{ for: id + '-type' }"
    >
      <Select
        :id="id + '-type'"
        v-model="profile.kind"
        :disabled="disabled"
        :aria-label="t('common.type')"
        :placeholder="t('common.type')"
        :options="[
          { value: 'individual', label: t('developerDetails.individual') },
          { value: 'organization', label: t('developerDetails.organization') },
        ]"
      />
    </FormItem>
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
select {
  width: 100%;
}
</style>
