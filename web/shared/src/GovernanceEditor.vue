<script setup lang="ts">
import { Collapse, CollapseItem } from '@arco-design/web-vue'
import GovernanceFields from './GovernanceFields.vue'
import type { GovernanceLimits } from './api'
import { t } from './locale'
const policy = defineModel<GovernanceLimits>()
</script>
<template>
  <Collapse
    class="governance-editor"
    :bordered="false"
    expand-icon-position="right"
    ><CollapseItem
      key="limits"
      :header="t('governance.title')"
    >
      <GovernanceFields v-model="policy" /> </CollapseItem
  ></Collapse>
</template>
<style scoped>
.governance-editor :deep(.arco-collapse-item-header) {
  padding-inline-start: 0;
  background: transparent;
}
.governance-editor :deep(.arco-collapse-item-content) {
  padding-inline: 0;
  background: transparent;
}
.governance-editor :deep(.arco-collapse-item-content-box) {
  padding-inline: 0;
}
</style>
