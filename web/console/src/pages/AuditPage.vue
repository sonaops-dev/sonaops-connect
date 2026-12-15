<script setup lang="ts">
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import { usePageData } from '../../../shared/src/pageData'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Audit } from '../consoleAPI'
const { data: audits, busy, error, refresh } = usePageData(() => admin.list<Audit>('audit'), [])
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <section class="panel">
      <div class="table-wrap">
        <DataTable v-if="audits.length" :rows="audits" :columns="['时间', '操作者', '操作', '对象']">
          <template #default="{ row: r, column }">
            <template v-if="column === 0">{{ timestamp(r.occurred_at) }}</template>
            <template v-if="column === 1">{{ r.actor }}</template>
            <template v-if="column === 2"
              ><code>{{ r.action }}</code></template
            >
            <template v-if="column === 3">{{ r.subject }}</template>
          </template>
        </DataTable>
        <EmptyState v-else title="尚无审计记录" detail="平台产生管理与安全操作后，可在此查询。" />
      </div>
    </section>
  </PageView>
</template>
