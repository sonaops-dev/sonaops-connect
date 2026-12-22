<script setup lang="ts">
import { Input } from '@arco-design/web-vue'
import { computed, ref, useId, watchEffect } from 'vue'
import { t } from '../../../shared/src/locale'
import { validBusinessPath } from './publicRoutePath'

const props = defineProps<{
  label: string
  prefix: string
  placeholder: string
  literal?: boolean
}>()
const path = defineModel<string>({ required: true })
const root = ref<HTMLElement>()
const id = useId()
const issue = computed(() =>
  path.value && !validBusinessPath(path.value, props.prefix, props.literal)
    ? t('routeForm.invalidBusinessPath')
    : '',
)
watchEffect(() => root.value?.querySelector('input')?.setCustomValidity(issue.value), {
  flush: 'post',
})
</script>

<template>
  <label ref="root">
    {{ label }}
    <Input
      v-model="path"
      :placeholder="placeholder"
      :error="!!issue"
      :input-attrs="{
        'aria-label': label,
        'aria-describedby': issue ? id : undefined,
        required: true,
      }"
    >
      <template #prefix
        ><code>{{ prefix }}</code></template
      >
    </Input>
    <span
      v-if="issue"
      :id="id"
      class="path-error"
      >{{ issue }}</span
    >
  </label>
</template>

<style scoped>
.path-error {
  color: rgb(var(--danger-6));
  font-size: 12px;
}
</style>
