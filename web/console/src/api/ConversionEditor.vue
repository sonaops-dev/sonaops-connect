<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { Select } from '@arco-design/web-vue'
import type { Conversion } from '../../../shared/src/api'
import JSONValue from './JSONValue.vue'

defineProps<{ label: string }>()
const conversion = defineModel<Conversion>()
const kinds: Conversion['kind'][] = ['string', 'integer', 'number', 'boolean', 'date', 'enum', 'mask']

function change(kind: Conversion['kind'] | '') {
  conversion.value = kind ? { kind } : undefined
}
</script>

<template>
  <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ label }}</span><Select :model-value="conversion?.kind ?? ''" :aria-label="label" :options="[{label: t('conversionEditor.keepType'), value: ''}, ...kinds.map(kind => ({label: kind, value: kind}))]" @change="value => change(value as Conversion['kind'] | '')" /></div>
  <JSONValue
    v-if="conversion?.kind === 'enum'"
    :model-value="conversion.values"
    :label="t('conversionEditor.enumMappingJsonObject')"
    @update:model-value="conversion.values = $event as Record<string, unknown>"
  />
</template>
