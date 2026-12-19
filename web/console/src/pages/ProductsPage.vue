<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Alert, Button, Input, Select, Textarea } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import CopyButton from '../../../shared/src/CopyButton.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import PageView from '../../../shared/src/PageView.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { confirmDiscard } from '../../../shared/src/decision'
import { useAction, usePageData, type PageHeading } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useSearch } from '../../../shared/src/useSearch'
import { useConsoleAccess } from '../access'
import { admin, type Product, type ProductService, type Service } from '../consoleAPI'
import { useProducts } from '../products'

defineProps<{ heading: PageHeading }>()
const access = useConsoleAccess()
const { data: products, status, error, refresh, selectProduct } = useProducts()
providePageVisibility(status, refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const rows = computed(() =>
  products.value.filter((product) => matches([product.name, product.key, product.description])),
)

const editor = ref<Product>()
const original = ref('')
const remove = ref<Product>()
const inspectedID = ref('')
const inspected = computed(() => products.value.find((product) => product.id === inspectedID.value))
const shareServiceID = ref('')
const unshare = ref<ProductService>()
const { busy: saving, error: actionError, run } = useAction()
const {
  data: serviceDirectory,
  status: serviceStatus,
  error: serviceError,
  refreshWith: refreshService,
} = usePageData(
  async () => ({ productID: '', references: [] as ProductService[], choices: [] as Service[] }),
  { productID: '', references: [], choices: [] },
  { immediate: false },
)
const references = computed(() =>
  serviceDirectory.value.productID === inspectedID.value ? serviceDirectory.value.references : [],
)
const canShare = (productID: string, service: Pick<Service, 'id' | 'owner_product_id'>) =>
  access.can('products:share', 'product', productID) &&
  access.can('products:share', 'product', service.owner_product_id) &&
  access.can('services:read', 'service', service.id)

const serviceChoices = computed(() =>
  serviceDirectory.value.productID !== inspectedID.value
    ? []
    : serviceDirectory.value.choices
        .filter(
          (service) =>
            service.owner_product_id !== inspectedID.value &&
            canShare(inspectedID.value, service) &&
            !references.value.some((reference) => reference.id === service.id),
        )
        .map((service) => ({
          label: service.name + ' · ' + service.identifier,
          value: service.id,
        })),
)
const dirty = computed(() => !!editor.value && JSON.stringify(editor.value) !== original.value)
const editedSinceLoad = computed(() => {
  if (!editor.value?.id) return false
  const live = products.value.find((product) => product.id === editor.value?.id)
  return !live || JSON.stringify(live) !== original.value
})
const valid = computed(
  () =>
    !!editor.value?.name.trim() &&
    /^[a-z][a-z0-9._-]{0,79}$/.test(editor.value.key) &&
    !editedSinceLoad.value,
)

function open(product?: Product) {
  actionError.value = ''
  editor.value = product ? { ...product } : { id: '', key: '', name: '', description: '' }
  original.value = JSON.stringify(editor.value)
}
async function canLeave() {
  return !saving.value && (!dirty.value || (await confirmDiscard(t('products.discard'))))
}
defineExpose({ canLeave })
async function closeEditor() {
  if (await canLeave()) editor.value = undefined
}
async function prepareDeletion() {
  if (!editor.value || !(await canLeave())) return
  remove.value = { ...editor.value }
  editor.value = undefined
  actionError.value = ''
}
function prepareUnshare(reference: ProductService) {
  unshare.value = reference
  actionError.value = ''
}
function warnUnsaved(event: BeforeUnloadEvent) {
  if (dirty.value || saving.value) event.preventDefault()
}
onMounted(() => window.addEventListener('beforeunload', warnUnsaved))
onUnmounted(() => window.removeEventListener('beforeunload', warnUnsaved))

async function save() {
  if (!editor.value || !valid.value || status.value !== 'ready') return
  const { id, key, name, description } = editor.value
  await run(async () => {
    await admin.send(id ? 'products/' + id : 'products', id ? 'PUT' : 'POST', {
      ...(id ? {} : { key }),
      name: name.trim(),
      description: description.trim(),
    })
    editor.value = undefined
    await refresh()
  }, t('enableDialog.changesSaved'))
}
async function deleteProduct() {
  const id = remove.value?.id
  if (!id || status.value !== 'ready') return
  await run(async () => {
    await admin.send('products/' + id, 'DELETE')
    remove.value = undefined
    await refresh()
  }, t('enableDialog.changesSaved'))
}
function loadServices() {
  const productID = inspectedID.value
  return refreshService(async () => {
    const [references, choices] = await Promise.all([
      admin.list<ProductService>('products/' + productID + '/services'),
      access.can('products:share', 'product', productID) && access.can('services:read')
        ? admin.list<Service>('services')
        : Promise.resolve([]),
    ])
    return { productID, references, choices }
  })
}
function openServices(id: string) {
  inspectedID.value = id
  shareServiceID.value = ''
  actionError.value = ''
  void loadServices()
}
async function changeShare(serviceID: string, method: 'PUT' | 'DELETE') {
  const productID = inspectedID.value
  if (!productID || !serviceID || serviceStatus.value !== 'ready') return
  await run(async () => {
    await admin.send('products/' + productID + '/services/' + serviceID, method)
    shareServiceID.value = ''
    unshare.value = undefined
    await loadServices()
  }, t('enableDialog.changesSaved'))
}
</script>

<template>
  <PageView
    layout="list"
    :title="heading.title"
    :load-status="status"
    :load-error="error"
    :reload="refresh"
    :reload-disabled="saving"
  >
    <template #actions>
      <Button
        v-if="access.isAdmin()"
        type="primary"
        :disabled="status !== 'ready'"
        @click="open()"
        >{{ t('products.create') }}</Button
      >
    </template>
    <section class="panel list-surface">
      <SearchForm @search="applySearch">
        <template #query>
          <Input
            v-model="draftSearch"
            allow-clear
            :placeholder="t('products.search')"
            :input-attrs="{ 'aria-label': t('products.search') }"
          />
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :rows="rows"
          :columns="[
            t('common.name'),
            t('products.key'),
            t('common.description'),
            t('common.actions'),
          ]"
          :column-widths="[200, 144]"
          :action-column-width="196"
        >
          <template #default="{ row, column }">
            <span v-if="column === 0">{{ row.name }}</span>
            <span v-else-if="column === 1"
              ><code>{{ row.key }}</code
              ><CopyButton
                :value="row.key"
                :name="t('products.key')"
            /></span>
            <span v-else-if="column === 2">{{ row.description || '-' }}</span>
            <template v-else>
              <Button
                type="text"
                @click="openServices(row.id)"
                >{{ t('products.viewServices') }}</Button
              >
              <Button
                v-if="access.can('products:write', 'product', row.id)"
                type="text"
                :disabled="status !== 'ready'"
                @click="open(row)"
                >{{ t('apIs.edit') }}</Button
              >
            </template>
          </template>
          <template #empty>
            <EmptyState>
              <Button
                v-if="search"
                type="text"
                @click="clearSearch"
                >{{ t('apiUx.clearFilters') }}</Button
              >
            </EmptyState>
          </template>
        </DataTable>
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="editor"
        :title="t(editor.id ? 'products.edit' : 'products.create')"
        :submit="t('common.save')"
        :busy="saving"
        :error="actionError"
        :submit-disabled="!valid || status !== 'ready'"
        @close="closeEditor"
        @submit="save"
      >
        <Alert
          v-if="editedSinceLoad"
          type="warning"
          >{{ t('pageView.recordChanged') }}</Alert
        >
        <label>
          {{ t('common.name')
          }}<Input
            v-model="editor.name"
            required
            :max-length="120"
            :disabled="saving"
          />
        </label>
        <label v-if="!editor.id">
          {{ t('products.key')
          }}<Input
            v-model.trim="editor.key"
            required
            :max-length="80"
            placeholder="crm"
            :disabled="saving"
          />
        </label>
        <p v-else>
          <code>{{ editor.key }}</code>
          <CopyButton
            :value="editor.key"
            :name="t('products.key')"
          />
        </p>
        <label>
          {{ t('common.description')
          }}<Textarea
            v-model="editor.description"
            :max-length="4000"
            :auto-size="{ minRows: 3 }"
            :disabled="saving"
          />
        </label>
        <template
          v-if="editor.id && access.can('products:write', 'product', editor.id)"
          #actions
        >
          <Button
            status="danger"
            type="text"
            :disabled="saving || status !== 'ready'"
            @click="prepareDeletion"
          >
            {{ t('products.delete') }}
          </Button>
        </template>
      </Modal>
      <Modal
        v-else-if="remove"
        danger
        :title="t('products.deleteTitle', { name: remove.name })"
        :submit="t('products.delete')"
        :busy="saving"
        :error="actionError"
        :submit-disabled="status !== 'ready'"
        @close="remove = undefined"
        @submit="deleteProduct"
      >
        <p>{{ t('products.deleteHelp') }}</p>
      </Modal>
      <Modal
        v-else-if="inspected"
        wide
        :title="t('products.serviceTitle', { name: inspected.name })"
        :submit="unshare ? t('products.removeShare') : undefined"
        :busy="saving"
        :error="actionError || serviceError"
        :submit-disabled="serviceStatus !== 'ready'"
        @close="unshare ? (unshare = undefined) : (inspectedID = '')"
        @submit="unshare && changeShare(unshare.id, 'DELETE')"
      >
        <p v-if="unshare">{{ t('products.removeShareHelp', { name: unshare.name }) }}</p>
        <template v-else>
          <nav class="action-row">
            <a
              v-if="access.can('services:read')"
              href="#services"
              @click="selectProduct(inspected.id)"
              >{{ t('console.services') }}</a
            >
            <a
              v-if="access.can('api-groups:read')"
              href="#api-groups"
              @click="selectProduct(inspected.id)"
              >{{ t('console.apiGroups') }}</a
            >
            <a
              v-if="access.can('apis:read')"
              href="#apis"
              @click="selectProduct(inspected.id)"
              >{{ t('console.apis') }}</a
            >
          </nav>
          <p
            v-if="serviceStatus === 'initial-loading'"
            role="status"
          >
            {{ t('common.loading') }}
          </p>
          <Button
            v-else-if="serviceStatus !== 'ready'"
            type="text"
            @click="loadServices"
            >{{ t('pageView.refresh') }}</Button
          >
          <template v-else>
            <div
              v-if="serviceChoices.length"
              class="action-row"
            >
              <Select
                v-model="shareServiceID"
                allow-search
                :aria-label="t('products.serviceToShare')"
                :placeholder="t('products.serviceToShare')"
                :options="serviceChoices"
                :disabled="saving"
              />
              <Button
                type="primary"
                :disabled="!shareServiceID"
                :loading="saving"
                @click="changeShare(shareServiceID, 'PUT')"
              >
                {{ t('products.addShare') }}
              </Button>
            </div>
            <DataTable
              :rows="references"
              :columns="[t('common.name'), t('products.relationship'), t('common.actions')]"
              :action-column-width="128"
            >
              <template #default="{ row, column }">
                <span v-if="column === 0"
                  >{{ row.name }} <code>{{ row.identifier }}</code></span
                >
                <span v-else-if="column === 1">{{
                  t(row.owned ? 'products.owned' : 'products.shared')
                }}</span>
                <Button
                  v-else-if="!row.owned && canShare(inspected.id, row)"
                  type="text"
                  :disabled="saving"
                  @click="prepareUnshare(row)"
                  >{{ t('products.removeShare') }}</Button
                >
              </template>
            </DataTable>
          </template>
        </template>
      </Modal>
    </template>
  </PageView>
</template>
