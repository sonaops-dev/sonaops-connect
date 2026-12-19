<script setup lang="ts">
import { ref } from 'vue'
import { Message, Option, Select } from '@arco-design/web-vue'
import { locale, setLocale, t } from './locale'
const busy = ref(false)
async function change(value: string) {
  if (busy.value || value === locale.value) return
  busy.value = true
  try {
    await setLocale(value)
  } catch {
    Message.error(t('startup.loadFailed'))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Select
    class="language-select"
    :model-value="locale"
    :aria-label="t('common.language')"
    :loading="busy"
    :disabled="busy"
    @change="change(String($event))"
  >
    <Option
      value="en"
      lang="en"
      >English</Option
    >
    <Option
      value="zh-CN"
      lang="zh-CN"
      >简体中文</Option
    >
  </Select>
</template>

<style scoped>
.language-select {
  width: 104px;
}
</style>
