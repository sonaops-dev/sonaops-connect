<script setup lang="ts">
import { computed } from 'vue'
import { t } from '../../shared/src/locale'
import type { AuthProfile, UpstreamConfig } from './consoleAPI'
import { upstreamChanges } from './upstreamComparison'

const props = defineProps<{
  current: UpstreamConfig | null
  next: UpstreamConfig
  nextLabel: string
  currentLabel: string
  profiles: AuthProfile[]
}>()
const rows = computed(() => upstreamChanges(props.current, props.next, props.profiles))
</script>
<template>
  <div
    v-if="rows.length"
    class="change-set"
  >
    <table
      v-if="current"
      class="change-table"
    >
      <thead>
        <tr>
          <th scope="col">{{ t('upstreamChanges.field') }}</th>
          <th scope="col">{{ currentLabel }}</th>
          <th scope="col">{{ nextLabel }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="row in rows"
          :key="row.key"
        >
          <th scope="row">{{ row.label }}</th>
          <td :data-label="currentLabel">{{ row.before }}</td>
          <td :data-label="nextLabel">{{ row.after }}</td>
        </tr>
      </tbody>
    </table>
    <dl
      v-else
      class="initial-values"
    >
      <div
        v-for="row in rows"
        :key="row.key"
      >
        <dt>{{ row.label }}</dt>
        <dd>{{ row.after }}</dd>
      </div>
    </dl>
  </div>
  <p
    v-else
    class="no-changes muted"
  >
    {{ t('upstreamChanges.noConfigurationDifferences') }}
  </p>
</template>
<style scoped>
.change-set {
  container-type: inline-size;
  min-width: 0;
  overflow-wrap: anywhere;
  line-height: 22px;
}
.change-table {
  border-collapse: collapse;
  text-align: start;
  table-layout: fixed;
  width: 100%;
}
.change-table :is(th, td) {
  padding: 10px 12px;
  vertical-align: top;
  text-align: start;
  border-block-end: 1px solid var(--color-border-2);
  font-weight: 400;
}
.change-table thead th {
  background: var(--color-fill-2);
  font-weight: 500;
}
.change-table th:first-child {
  width: 24%;
}
.change-table tbody th,
.change-table td:first-of-type,
.initial-values dt {
  color: var(--color-text-2);
}
.change-table td {
  white-space: pre-wrap;
}
.initial-values,
.no-changes,
.initial-values dd {
  margin: 0;
}
.initial-values {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr));
  gap: 12px 24px;
}
.initial-values dt {
  margin-bottom: 4px;
}
@container (max-width:599px) {
  .change-table,
  .change-table tbody,
  .change-table tr,
  .change-table :is(td, th) {
    display: block;
  }
  .change-table thead {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
  .change-table tr {
    border-bottom: 1px solid var(--color-border-2);
    padding-block: 12px;
  }
  .change-table :is(th, td) {
    padding: 0;
    border: 0;
  }
  .change-table tbody th:first-child {
    width: auto;
    font-weight: 500;
    color: var(--color-text-1);
  }
  .change-table td {
    display: grid;
    grid-template-columns: minmax(86px, 30%) minmax(0, 1fr);
    gap: 12px;
    margin-top: 4px;
  }
  .change-table td::before {
    content: attr(data-label);
    color: var(--color-text-2);
  }
}
</style>
