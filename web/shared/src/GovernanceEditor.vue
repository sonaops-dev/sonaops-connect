<script setup lang="ts">
import { Collapse, CollapseItem } from '@arco-design/web-vue'
import GovernanceFields from './GovernanceFields.vue'
import type { GovernanceLimits } from './api'
import { t } from './locale'
const policy = defineModel<GovernanceLimits>()
</script>
<template>
  <Collapse class="governance-editor"
    ><CollapseItem
      key="limits"
      :header="t('governance.title')"
    >
      <GovernanceFields v-model="policy" /> </CollapseItem
  ></Collapse>
</template>
<style scoped>
.governance-editor {
  margin-block: 16px;
}
</style>
