<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { computed, ref, watch } from 'vue'
import { Input } from '@arco-design/web-vue'
import { IconSearch } from '@arco-design/web-vue/es/icon'
import { locale, t } from '../../shared/src/locale'
import DataTable from '../../shared/src/DataTable.vue'
import EmptyState from '../../shared/src/EmptyState.vue'
import type { UpstreamAPIReference } from './consoleAPI'

const props = defineProps<{
  upstreamId: string
  references: UpstreamAPIReference[]
  canRead: boolean
  isAdmin: boolean
}>()

const statuses = {
  published: { label: 'upstreams.referencePublished', badge: 'success' },
  unpublished: { label: 'upstreams.referenceUnpublished', badge: 'normal' },
  pending_attach: { label: 'upstreams.referencePendingAttach', badge: 'warning' },
  pending_switch: { label: 'upstreams.referencePendingSwitch', badge: 'warning' },
} as const
const query = ref('')
const page = ref(1)
const pageSize = ref(20)
watch(query, () => {
  page.value = 1
})
const rows = computed(() => {
  const terms = query.value.trim().toLocaleLowerCase(locale.value).split(/\s+/).filter(Boolean)
  return props.references.filter((api) => {
    const text = [api.name, api.method, api.path, api.upstream_path]
      .join(' ')
      .toLocaleLowerCase(locale.value)
    return terms.every((term) => text.includes(term))
  })
})

function apiLink(id?: string) {
  return (
    '#apis?' +
    new URLSearchParams(id ? { id, upstream: props.upstreamId } : { upstream: props.upstreamId })
  )
}
</script>

<template>
  <section class="panel upstream-api-references">
    <template v-if="canRead && references.length">
      <div class="panel-title reference-toolbar">
        <Input
          v-model="query"
          allow-clear
          :input-attrs="{ 'aria-label': t('upstreams.searchReferencedApis') }"
          :placeholder="t('upstreams.searchReferencedApis')"
          class="reference-search"
        >
          <template #prefix><IconSearch aria-hidden="true" /></template>
        </Input>
        <a :href="apiLink()">{{ t('upstreams.openApiManagement') }}</a>
      </div>
      <DataTable
        v-if="rows.length"
        v-model:page="page"
        :rows="rows"
        v-model:page-size="pageSize"
        :unpaginated="rows.length <= 20"
        :column-min-widths="[180, 100, 180, 180, 140]"
        :columns="[
          t('routeForm.apiName'),
          t('callLogs.method'),
          t('upstreams.publicApiPath'),
          t('upstreams.upstreamApiPath'),
          t('apIs.release'),
        ]"
      >
        <template #default="{ row, column }">
          <a
            v-if="column === 0"
            :href="apiLink(row.id)"
            >{{ row.name }}</a
          >
          <code v-else-if="column === 1">{{ row.method }}</code>
          <code v-else-if="column === 2">{{ row.path }}</code>
          <code v-else-if="column === 3">{{ row.upstream_path || '-' }}</code>
          <StatusText
            v-else
            :status="statuses[row.status].badge"
            :text="t(statuses[row.status].label)"
          />
        </template>
      </DataTable>
      <EmptyState
        v-else
        :description="t('upstreams.noMatchingReferencedApis')"
      />
    </template>
    <EmptyState
      v-else
      :description="
        t(
          !canRead
            ? 'upstreams.apiReadRequired'
            : isAdmin
              ? 'upstreams.noReferencedApis'
              : 'upstreams.noVisibleReferencedApis',
        )
      "
    >
      <template
        v-if="canRead"
        #default
      >
        <a :href="apiLink()">{{ t('upstreams.openApiManagement') }}</a>
      </template>
    </EmptyState>
  </section>
</template>

<style scoped>
.reference-toolbar {
  gap: 12px;
  flex-wrap: wrap;
}
.reference-search {
  max-inline-size: 25rem;
}
</style>
