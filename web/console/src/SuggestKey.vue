<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import { IconThunderbolt } from '@arco-design/web-vue/es/icon'
import { locale } from '../../shared/src/locale'
const props = defineProps<{ name: string; prefix: string; disabled?: boolean }>()
const key = defineModel<string>()
function generate() {
  const slug = props.name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  const id = slug || crypto.getRandomValues(new Uint32Array(1))[0].toString(36)
  const candidate = /^[a-z]/.test(slug) ? slug : props.prefix + '-' + id
  key.value = candidate.slice(0, 63).replace(/-+$/, '')
}
</script>
<template>
  <Button
    v-if="!key"
    type="text"
    size="mini"
    :disabled="disabled"
    @click="generate"
    ><template #icon><IconThunderbolt /></template
    >{{ locale === 'zh-CN' ? '生成标识' : 'Generate key' }}</Button
  >
</template>
