<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Select } from '@arco-design/web-vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import { locale } from '../../shared/src/locale'
const props = defineProps<{ available: string[]; disabled: boolean }>()
const scopes = defineModel<string[]>({ required: true })
const zh = computed(() => locale.value === 'zh-CN')
const options = computed(() =>
  [
    {
      value: 'catalog',
      label: zh.value ? '浏览接口目录' : 'Browse APIs',
      items: ['groups:read', 'apis:read', 'schemas:read'],
    },
    {
      value: 'simulate',
      label: zh.value ? '模拟测试' : 'Run simulations',
      items: ['apis:read', 'apis:simulate'],
    },
    {
      value: 'upstream',
      label: zh.value ? '维护上游服务' : 'Operate upstream services',
      items: [
        'upstreams:read',
        'upstreams:write',
        'upstreams:test',
        'upstreams:apply',
        'upstreams:restore',
        'apis:read',
      ],
    },
    {
      value: 'health',
      label: zh.value ? '查看运行概况' : 'Check gateway health',
      items: ['overview:read', 'gateway:read'],
    },
  ].filter((item) => item.items.every((scope) => props.available.includes(scope))),
)
const choice = ref('')
const additions = computed(
  () =>
    options.value
      .find((item) => item.value === choice.value)
      ?.items.filter((scope) => !scopes.value.includes(scope)) ?? [],
)
function apply() {
  if (!props.disabled && additions.value.length)
    scopes.value = [...scopes.value, ...additions.value]
  choice.value = ''
}
</script>
<template>
  <div
    class="scope-presets"
    v-if="options.length"
  >
    <Select
      v-model="choice"
      :options="options"
      :disabled="disabled"
      allow-clear
      :aria-label="zh ? '权限预设' : 'Scope presets'"
      :placeholder="zh ? '选择常用权限组合' : 'Choose a scope preset'"
    />
    <Button
      :disabled="disabled || !additions.length"
      @click="apply"
      ><template #icon><IconPlus /></template>{{ zh ? '添加权限' : 'Add scopes' }}</Button
    >
    <small
      v-if="choice"
      role="status"
      >{{ additions.length ? additions.join(' · ') : zh ? '已全部选择' : 'Already selected' }}
      <template v-if="choice === 'upstream'">
        {{
          zh
            ? '请为操作者授予具体上游及受影响 API 的资源权限。'
            : 'Grant access to the specific upstream and affected APIs separately.'
        }}
      </template>
    </small>
  </div>
</template>
<style scoped>
.scope-presets {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.scope-presets :deep(.arco-select) {
  flex: 1 1 180px;
}
.scope-presets small {
  flex-basis: 100%;
  overflow-wrap: anywhere;
  color: var(--color-text-2);
}
</style>
