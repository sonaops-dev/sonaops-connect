<script setup lang="ts">
import { computed, ref } from 'vue'
import { Checkbox } from '@arco-design/web-vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import { t } from '../../shared/src/locale'
const props = defineProps<{ value: string }>()
const wrap = ref(true)
const parts = computed(() => props.value.split(/(\$[A-Z_]+|--[\w-]+|\bcurl\b)/g))
</script>
<template>
  <div class="call-example">
    <div class="example-actions">
      <strong>cURL</strong><Checkbox v-model="wrap">{{ t('catalog.wrap') }}</Checkbox
      ><CopyButton
        icon-only
        :value="value"
        :name="t('catalog.callExample')"
      />
    </div>
    <pre
      :class="{ wrap }"
      tabindex="0"
    ><code><span v-for="(part,index) in parts" :key="index" :class="{syntax:index%2, variable:index%2 && part.startsWith('$')}">{{part}}</span></code></pre>
    <p>{{ t('catalog.callExampleHelp') }}</p>
  </div>
</template>
<style scoped>
.example-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 8px 4px 16px;
  border-bottom: 1px solid var(--color-border-2);
}
.example-actions,
pre {
  background: var(--color-fill-1);
}
strong {
  margin-right: auto;
}
pre {
  margin: 0;
  overflow: auto;
  white-space: pre;
  padding: 16px;
  font-size: 13px;
  line-height: 22px;
}
.wrap {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.syntax {
  color: rgb(var(--primary-7));
}
.variable {
  color: rgb(var(--green-7));
}
p {
  margin: 12px 0 0;
  overflow-wrap: anywhere;
  color: var(--color-text-2);
  line-height: 22px;
}
</style>
