<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Button, Input, Select, Textarea } from '@arco-design/web-vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Group } from '../consoleAPI'
import { useProducts } from '../products'
import ProductFilter from '../ProductFilter.vue'
import ProductPrerequisite from '../ProductPrerequisite.vue'
const { data: products, selectedProduct } = useProducts()
const writableProducts = computed(() =>
  products.value
    .filter((product) => access.can('products:write', 'product', product.id))
    .map((product) => ({ value: product.id, label: product.name })),
)
function initialProduct() {
  if (writableProducts.value.some((product) => product.value === selectedProduct.value))
    return selectedProduct.value
  return writableProducts.value.length === 1 ? writableProducts.value[0].value : ''
}
const {
  data: groups,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Group>('api-groups'), [])
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<Group>()
const initialRecord = ref('')
const originalGroup = ref<Group>()
const changed = computed(() => {
  if (!originalGroup.value || status.value !== 'ready') return false
  const current = groups.value.find((group) => group.id === originalGroup.value?.id)
  return (
    !current ||
    current.name !== originalGroup.value.name ||
    current.key !== originalGroup.value.key ||
    current.description !== originalGroup.value.description
  )
})
const dirty = computed(() => !!record.value && JSON.stringify(record.value) !== initialRecord.value)
async function canLeave() {
  return !saving.value && (!dirty.value || (await confirmDiscard(t('draftGuard.group'))))
}
defineExpose({ canLeave })
async function closeGroup() {
  if (await canLeave()) record.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || dirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
function openGroup(row?: Group) {
  if (status.value !== 'ready' || saving.value) return
  actionError.value = ''
  originalGroup.value = row ? { ...row } : undefined
  record.value = row
    ? { ...row }
    : { id: '', name: '', description: '', product_id: initialProduct() }
  initialRecord.value = JSON.stringify(record.value)
}
async function save() {
  const entry = record.value
  if (!entry || status.value !== 'ready' || changed.value || saving.value || !entry.product_id)
    return
  return run(async () => {
    await admin.send(
      entry.id ? 'api-groups/' + entry.id : 'api-groups',
      entry.id ? 'PUT' : 'POST',
      {
        ...(!entry.id ? { product_id: entry.product_id } : {}),
        name: entry.name,
        key: entry.key || undefined,
        description: entry.description,
      },
    )
    record.value = undefined
    await refresh()
  }, t('enableDialog.changesSaved'))
}

const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const page = ref(1)
const pageSize = ref(10)
const visibleGroups = computed(() =>
  groups.value.filter(
    (row) =>
      (!selectedProduct.value || row.product_id === selectedProduct.value) &&
      matches([row.name, row.description, row.product]),
  ),
)
watch([search, selectedProduct], () => {
  page.value = 1
})
</script>

<template>
  <PageView
    layout="list"
    :title="props.heading.title"
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    :reload-disabled="saving"
  >
    <template #after-title><ProductFilter /></template>
    <template #actions>
      <Button
        v-if="access.can('api-groups:write') && writableProducts.length"
        type="primary"
        :disabled="status !== 'ready' || saving"
        @click="openGroup()"
        >{{ t('groups.newGroup') }}</Button
      >
    </template>
    <ProductPrerequisite v-if="access.can('api-groups:write') && !writableProducts.length" />
    <section
      v-if="groups.length || writableProducts.length || !access.can('api-groups:write')"
      class="panel list-surface"
    >
      <SearchForm @search="applySearch">
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('groups.searchExample')"
            :input-attrs="{ 'aria-label': t('groups.searchExample') }"
            allow-clear
          />
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :action-column-width="96"
          v-model:page="page"
          v-model:page-size="pageSize"
          :scroll-key="`${search}/${page}/${pageSize}`"
          :rows="visibleGroups"
          :column-widths="[220, 160]"
          :columns="[
            t('groups.groupName'),
            t('products.product'),
            t('common.description'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column }">
            <span v-if="column === 0">{{ r.name }}</span>
            <template v-if="column === 1">{{ r.product || '-' }}</template>
            <template v-if="column === 2">{{ r.description || '-' }}</template>
            <template v-if="column === 3"
              ><Button
                v-if="access.can('api-groups:write', 'api_group', r.id)"
                type="text"
                :disabled="status !== 'ready' || saving"
                :aria-label="
                  t('rowActions.resource', { action: t('apIs.edit'), name: r.name, id: r.id })
                "
                @click="openGroup(r)"
                >{{ t('apIs.edit') }}</Button
              ></template
            >
          </template>
          <template #empty>
            <EmptyState
              ><Button
                v-if="search"
                type="text"
                @click="clearSearch"
                >{{ t('apiUx.clearFilters') }}</Button
              ></EmptyState
            >
          </template>
        </DataTable>
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :visible="['ready', 'refreshing', 'stale'].includes(status)"
        :title="record.id ? t('groups.editApiGroup') : t('groups.newApiGroup')"
        :submit="t('common.save')"
        :busy="saving"
        :submit-disabled="status !== 'ready' || changed || !record.product_id"
        :error="actionError"
        @close="closeGroup"
        @submit="save"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="changed"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <div
          v-if="!record.id"
          class="control-field"
        >
          <span>{{ t('products.title') }}</span>
          <Select
            v-model="record.product_id"
            :aria-label="t('products.select')"
            :placeholder="t('products.select')"
            :options="writableProducts"
            :disabled="saving"
            allow-search
          />
        </div>
        <p v-else-if="record.product">{{ record.product }}</p>
        <p v-if="record.key">
          <code>{{ record.key }}</code>
          <CopyButton
            :value="record.key"
            :name="t('groups.stableGroupKey')"
          />
        </p>
        <label
          >{{ t('common.name')
          }}<Input
            v-model="record.name"
            :disabled="saving"
            :placeholder="t('groups.nameExample')"
            :input-attrs="{ required: true }"
            :max-length="120"
        /></label>
        <label v-if="!record.id"
          >{{ t('groups.stableGroupKey')
          }}<Input
            v-model="record.key"
            :disabled="saving"
            :max-length="80"
            :input-attrs="{ 'aria-label': t('groups.stableGroupKey') }"
            placeholder="orders"
            ><template #suffix
              ><SuggestKey
                v-if="!record.id"
                v-model="record.key"
                :name="record.name"
                :disabled="saving"
                prefix="group" /></template></Input
        ></label>
        <label
          >{{ t('common.description')
          }}<Textarea
            v-model="record.description"
            :disabled="saving"
            :placeholder="t('groups.descriptionExample')"
            :auto-size="{ minRows: 3 }"
        /></label>
      </Modal>
    </template>
  </PageView>
</template>
