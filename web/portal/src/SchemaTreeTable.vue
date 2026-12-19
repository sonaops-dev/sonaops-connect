<script setup lang="ts">
import { businessColumns } from '../../shared/src/typography'
import { computed } from 'vue'
import { Table } from '@arco-design/web-vue'
import { IconMinus, IconPlus } from '@arco-design/web-vue/es/icon'
import type { Schema } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import TableScrollRegion from '../../shared/src/TableScrollRegion.vue'

const props = withDefaults(defineProps<{ schema: Schema; name: string; required?: boolean }>(), {
  required: undefined,
})

interface SchemaRow {
  key: string
  name: string
  type: string
  required: string
  description: string
  children?: SchemaRow[]
}

function toRow(schema: Schema, name: string, path: string[], required?: boolean): SchemaRow {
  const type = Array.isArray(schema.type) ? schema.type.join(' | ') : schema.type
  const children = Object.entries(schema.properties ?? {}).map(([key, value]) =>
    toRow(value, key, [...path, 'properties', key], schema.required?.includes(key) ?? false),
  )
  if (schema.items)
    children.push(toRow(schema.items, t('schemaEditor.arrayItem'), [...path, 'items']))
  return {
    key: JSON.stringify(path),
    name,
    type: [type, schema.format].filter(Boolean).join(' · ') || schema.reference?.key || '-',
    required: required === undefined ? '-' : t(required ? 'common.required' : 'catalog.optional'),
    description: schema.description || '-',
    children: children.length ? children : undefined,
  }
}

const rows = computed(() => [toRow(props.schema, props.name, [], props.required)])
const columns = computed(() => [
  { title: t('common.name'), dataIndex: 'name', width: 190, ellipsis: true, tooltip: true },
  { title: t('common.type'), dataIndex: 'type', width: 125, ellipsis: true, tooltip: true },
  { title: t('common.required'), dataIndex: 'required', width: 100 },
  { title: t('common.description'), dataIndex: 'description', ellipsis: true, tooltip: true },
])
</script>

<template>
  <TableScrollRegion :name="name">
    <Table
      :columns="businessColumns(columns)"
      :data="rows"
      :default-expanded-keys="['[]']"
      :indent-size="16"
      :scroll="{ x: 620 }"
      :bordered="false"
      :pagination="false"
      row-key="key"
      size="small"
    >
      <template #expand-icon="{ expanded, record }">
        <IconMinus
          v-if="expanded"
          aria-hidden="true"
        />
        <IconPlus
          v-else
          aria-hidden="true"
        />
        <span class="schema-expand-label">{{ record.name }}</span>
      </template>
    </Table>
  </TableScrollRegion>
</template>

<style scoped>
.schema-expand-label {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}
</style>
