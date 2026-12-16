<script setup lang="ts">
import { locale, setLocale, t } from './locale'
</script>

<template>
  <select class="language-select" :value="locale" :aria-label="t('common.language')" @change="setLocale(($event.target as HTMLSelectElement).value)">
    <option value="en" lang="en">English</option>
    <option value="zh-CN" lang="zh-CN">简体中文</option>
  </select>
</template>
