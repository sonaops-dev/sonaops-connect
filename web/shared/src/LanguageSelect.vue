<script setup lang="ts">
import { Option, Select } from '@arco-design/web-vue'
import { locale, setLocale, t } from './locale'
</script>

<template>
  <Select
    class="language-select"
    :model-value="locale"
    :aria-label="t('common.language')"
    @change="setLocale(String($event))"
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
