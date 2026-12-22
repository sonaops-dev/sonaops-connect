<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { APIError } from '../../../shared/src/api'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Button, Input, Message, Select, Textarea } from '@arco-design/web-vue'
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
  const original = originalGroup.value
  if (!original || status.value !== 'ready') return false
  return groups.value.find((group) => group.id === original.id)?.generation !== original.generation
})
const groupNameMax = 120
const groupDescriptionMax = 4000
const fieldErrors = ref<Partial<Record<'name' | 'description' | 'key' | 'product_id', string>>>({})
const nameError = computed(() =>
  Array.from(record.value?.name.trim() ?? '').length > groupNameMax
    ? t('products.fieldTooLong', { limit: groupNameMax })
    : fieldErrors.value.name,
)
const descriptionError = computed(() =>
  Array.from(record.value?.description.trim() ?? '').length > groupDescriptionMax
    ? t('products.fieldTooLong', { limit: groupDescriptionMax })
    : fieldErrors.value.description,
)
const valid = computed(() => {
  const draft = record.value
  return (
    !!draft?.product_id &&
    !!draft.name.trim() &&
    !nameError.value &&
    !descriptionError.value &&
    (!draft.key || /^[a-z][a-z0-9._-]{0,79}$/.test(draft.key)) &&
    !fieldErrors.value.key &&
    !fieldErrors.value.product_id &&
    !changed.value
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
  fieldErrors.value = {}
  originalGroup.value = row ? { ...row } : undefined
  record.value = row
    ? { ...row }
    : { id: '', name: '', description: '', generation: 0, product_id: initialProduct() }
  initialRecord.value = JSON.stringify(record.value)
}
async function save() {
  const entry = record.value
  if (!entry || status.value !== 'ready' || saving.value || !valid.value) return
  return run(async () => {
    try {
      await admin.send(
        entry.id ? 'api-groups/' + entry.id : 'api-groups',
        entry.id ? 'PUT' : 'POST',
        {
          ...(entry.id
            ? { generation: entry.generation }
            : { product_id: entry.product_id, key: entry.key || undefined }),
          name: entry.name.trim(),
          description: entry.description.trim(),
        },
      )
    } catch (error) {
      if (error instanceof APIError && error.status === 409 && entry.id) {
        await refresh()
        if (changed.value) throw new Error(t('pageView.recordChanged'))
      }
      if (error instanceof APIError && error.status === 400) {
        const details = error.details as { field?: string; limit?: number } | undefined
        const field = details?.field
        const limit = details?.limit
        if (
          field === 'name' ||
          field === 'description' ||
          field === 'key' ||
          field === 'product_id'
        ) {
          if (error.code === 'FIELD_TOO_LONG' && limit)
            fieldErrors.value[field] = t('products.fieldTooLong', { limit })
          else if (field === 'key') fieldErrors.value[field] = t('groups.invalidKey')
          else if (field === 'name') fieldErrors.value[field] = t('groups.nameRequired')
          else if (field === 'product_id') fieldErrors.value[field] = t('products.select')
          else throw error
          document.getElementById('group-' + field)?.focus()
          return
        }
      }
      throw error
    }
    record.value = undefined
    await refresh()
    Message.success(t('enableDialog.changesSaved'))
  })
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
      v-if="groups.length || products.length || selectedProduct || !access.can('api-groups:write')"
      class="panel list-surface"
    >
      <SearchForm @search="applySearch">
        <ProductFilter class="list-toolbar__field" />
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
        :submit-disabled="status !== 'ready' || !valid"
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
            id="group-product_id"
            v-model="record.product_id"
            :error="!!fieldErrors.product_id"
            aria-describedby="group-product-error"
            @update:model-value="delete fieldErrors.product_id"
            :aria-label="t('products.select')"
            :placeholder="t('products.select')"
            :options="writableProducts"
            :disabled="saving"
            allow-search
          />
          <span
            v-if="fieldErrors.product_id"
            id="group-product-error"
            class="group-field-error"
            >{{ fieldErrors.product_id }}</span
          >
        </div>
        <p v-else-if="record.product">{{ record.product }}</p>
        <p v-if="record.id && record.key">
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
            :error="!!nameError"
            :input-attrs="{
              required: true,
              id: 'group-name',
              'aria-describedby': 'group-name-error',
            }"
            @update:model-value="delete fieldErrors.name"
          />
          <span
            v-if="nameError"
            id="group-name-error"
            class="group-field-error"
            >{{ nameError }}</span
          >
        </label>
        <label v-if="!record.id"
          >{{ t('groups.stableGroupKey')
          }}<Input
            v-model.trim="record.key"
            :error="!!fieldErrors.key"
            @update:model-value="delete fieldErrors.key"
            :disabled="saving"
            :max-length="80"
            :input-attrs="{ id: 'group-key', 'aria-describedby': 'group-key-error' }"
            placeholder="orders"
            ><template #suffix
              ><SuggestKey
                v-if="!record.id"
                v-model="record.key"
                :name="record.name"
                :disabled="saving"
                prefix="group"
              />
            </template>
          </Input>
          <span
            v-if="fieldErrors.key"
            id="group-key-error"
            class="group-field-error"
            >{{ fieldErrors.key }}</span
          >
        </label>
        <label
          >{{ t('common.description')
          }}<Textarea
            v-model="record.description"
            :disabled="saving"
            :placeholder="t('groups.descriptionExample')"
            :auto-size="{ minRows: 3 }"
            :error="!!descriptionError"
            :textarea-attrs="{
              id: 'group-description',
              'aria-describedby': 'group-description-error',
            }"
            @update:model-value="delete fieldErrors.description"
          />
          <span
            v-if="descriptionError"
            id="group-description-error"
            class="group-field-error"
            >{{ descriptionError }}</span
          >
        </label>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.group-field-error {
  color: rgb(var(--danger-6));
  font-size: 12px;
}
</style>
