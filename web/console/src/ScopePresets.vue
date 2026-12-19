<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Select } from '@arco-design/web-vue'
import { IconPlus } from '@arco-design/web-vue/es/icon'
import { t } from '../../shared/src/locale'
const props = defineProps<{ available: string[]; disabled: boolean }>()
const scopes = defineModel<string[]>({ required: true })
const options = computed(() =>
  [
    {
      value: 'catalog',
      label: t('scopePresets.browseApis'),
      items: ['products:read', 'api-groups:read', 'apis:read', 'schemas:read'],
    },
    {
      value: 'simulate',
      label: t('scopePresets.runSimulations'),
      items: ['apis:read', 'apis:simulate'],
    },
    {
      value: 'service',
      label: t('scopePresets.operateServices'),
      items: [
        'services:read',
        'services:write',
        'services:test',
        'services:apply',
        'services:restore',
        'apis:read',
      ],
    },
    {
      value: 'health',
      label: t('scopePresets.checkGatewayHealth'),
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
      :aria-label="t('scopePresets.scopePresets')"
      :placeholder="t('scopePresets.chooseScopePreset')"
    />
    <Button
      :disabled="disabled || !additions.length"
      @click="apply"
      ><template #icon><IconPlus /></template>{{ t('scopePresets.addScopes') }}</Button
    >
    <small
      v-if="choice"
      role="status"
      >{{ additions.length ? additions.join(' · ') : t('scopePresets.alreadySelected') }}
      <template v-if="choice === 'service'">
        {{ t('scopePresets.resourceAccessHint') }}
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
