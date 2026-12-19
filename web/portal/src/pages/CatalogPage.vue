<script setup lang="ts">
import { businessColumns, descriptionText } from '../../../shared/src/typography'
import { IconDown, IconRight } from '@arco-design/web-vue/es/icon'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import { useSearch } from '../../../shared/src/useSearch'
import CopyButton from '../../../shared/src/CopyButton.vue'
import CodePreview from '../../../shared/src/CodePreview.vue'
import TableScrollRegion from '../../../shared/src/TableScrollRegion.vue'
import { locale, t } from '../../../shared/src/locale'
import { computed, nextTick, ref, useId, watch } from 'vue'
import {
  Button,
  Card,
  Collapse,
  CollapseItem,
  Dropdown,
  Doption,
  InputSearch,
  Tooltip,
  Table,
  TabPane,
  Tabs,
  Descriptions,
  DescriptionsItem,
} from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { Parameter, PublicAPI } from '../../../shared/src/api'
import { portal } from '../portalAPI'
import { taskPeers } from '../taskOperations'
import { timestamp } from '../../../shared/src/api'
import SchemaTreeTable from '../SchemaTreeTable.vue'
import CatalogCallExample from '../CatalogCallExample.vue'

const props = defineProps<{ heading: PageHeading; selected: string }>()
const emit = defineEmits<{ debug: [id: string]; selectApi: [id: string, replace?: boolean] }>()
const {
  data: apis,
  busy,
  error,
  refresh,
  status,
} = usePageData(() => portal.list<PublicAPI>('catalog'), [])
providePageVisibility(status, refresh)
const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
const versionState = {
  active: 'apiVersion.active',
  deprecated: 'apiVersion.deprecated',
  retired: 'apiVersion.retired',
} as const
const matching = computed(() =>
  apis.value.filter((api) => matches([api.name, api.path, api.group, api.product, api.method])),
)
watch(draftSearch, applySearch)
const duplicateNames = computed(() => {
  const names = new Set<string>(),
    duplicates = new Set<string>()
  for (const api of apis.value) {
    const key = api.group_id + '|' + api.name
    if (names.has(key)) duplicates.add(key)
    names.add(key)
  }
  return duplicates
})
function showPath(api: PublicAPI) {
  return (
    duplicateNames.value.has(api.group_id + '|' + api.name) ||
    (!!search.value && matches([api.path]))
  )
}
function duration(seconds: number) {
  const unit =
    seconds && seconds % 86400 === 0 ? 'day' : seconds && seconds % 3600 === 0 ? 'hour' : 'second'
  return new Intl.NumberFormat(locale.value, { style: 'unit', unit, unitDisplay: 'long' }).format(
    seconds / (unit === 'day' ? 86400 : unit === 'hour' ? 3600 : 1),
  )
}
const chooseOpen = ref(false)
const selectedHeading = ref<HTMLElement>()
const catalogLayout = ref<HTMLElement>()
const showExampleColumn = ref(false)
const documentTab = ref<string | number>('request')
const catalogListId = useId()
const documentTitleId = useId()
watch(
  catalogLayout,
  (element, _, onCleanup) => {
    if (!element) {
      showExampleColumn.value = false
      return
    }
    const observer = new ResizeObserver(([entry]) => {
      showExampleColumn.value = Boolean(entry && entry.contentRect.width >= 1180)
    })
    observer.observe(element)
    onCleanup(() => observer.disconnect())
  },
  { flush: 'post' },
)
const openGroups = ref<string[]>([])
const grouped = computed(() => {
  const groups = new Map<string, { key: string; title: string; entries: PublicAPI[] }>()
  for (const api of matching.value) {
    const key = 'group:' + api.group_id
    let group = groups.get(key)
    if (!group) {
      group = { key, title: api.group || t('catalog.otherApis'), entries: [] }
      groups.set(key, group)
    }
    group.entries.push(api)
  }
  return [...groups.values()]
})
const productSections = computed(() => {
  const products = new Map<string, { id: string; name: string; groups: typeof grouped.value }>()
  for (const group of grouped.value) {
    const api = group.entries[0]
    let product = products.get(api.product_id)
    if (!product) {
      product = { id: api.product_id, name: api.product, groups: [] }
      products.set(api.product_id, product)
    }
    product.groups.push(group)
  }
  return [...products.values()]
})
const selectedApi = computed(() =>
  props.selected ? apis.value.find((api) => api.id === props.selected) : apis.value[0],
)
function openAPIExport(scope?: 'product' | 'group') {
  const params = new URLSearchParams()
  if (scope && selectedApi.value) {
    params.set('product_id', selectedApi.value.product_id)
    if (scope === 'group') params.set('group_id', selectedApi.value.group_id)
  }
  const download = document.createElement('a')
  download.href = '/manage/portal/openapi.json' + (params.size ? '?' + params : '')
  download.download = 'openapi.json'
  download.click()
}
watch(
  () => selectedApi.value?.id,
  () => {
    documentTab.value = 'request'
    nextTick(() =>
      catalogLayout.value
        ?.querySelector('[aria-current="true"]')
        ?.scrollIntoView({ block: 'nearest' }),
    )
  },
)
watch(showExampleColumn, (visible) => {
  if (visible && documentTab.value === 'example') documentTab.value = 'request'
})
watch(
  [selectedApi, search],
  ([api, query]) => {
    const currentGroup = grouped.value.find((group) => group.key === 'group:' + api?.group_id)
    if (query) openGroups.value = grouped.value.map((group) => group.key)
    else if (currentGroup && !openGroups.value.includes(currentGroup.key))
      openGroups.value = [...openGroups.value, currentGroup.key]
  },
  { immediate: true },
)

watch(
  [apis, () => props.selected],
  ([value, selected]) => {
    if (!selected && value[0]?.id) emit('selectApi', value[0].id, true)
  },
  { immediate: true },
)
watch(
  () => props.selected,
  (id, previous) => {
    if (id !== previous && search.value && !matching.value.some((api) => api.id === id)) {
      clearSearch()
    }
  },
)
function selectApi(id?: string) {
  if (!id) return
  const shouldFocus = chooseOpen.value
  chooseOpen.value = false
  emit('selectApi', id)
  void nextTick(() => {
    const heading = selectedHeading.value
    heading?.closest('.catalog-document')?.scrollTo({ top: 0 })
    if (shouldFocus) heading?.focus({ preventScroll: true })
  })
}
function toggleGroup(key: string) {
  openGroups.value = openGroups.value.includes(key)
    ? openGroups.value.filter((group) => group !== key)
    : [...openGroups.value, key]
}
const relatedTasks = computed(() =>
  taskPeers(apis.value, selectedApi.value).filter((peer) => peer.id !== selectedApi.value?.id),
)
const replacement = computed(() =>
  apis.value.find(
    (api) => api.id && api.id === selectedApi.value?.consumer_version?.replacement_api_id,
  ),
)
function openCatalogOperation(id?: string) {
  if (!id) return
  clearSearch()
  selectApi(id)
}
const groupMigrations = computed(() =>
  apis.value.filter(
    (api) =>
      api.group_id === selectedApi.value?.group_id &&
      api.consumer_version?.state === 'deprecated' &&
      api.id !== selectedApi.value.id,
  ),
)
const parameters = computed(() => {
  const request = selectedApi.value?.public_request
  if (!request) return []
  return (['path', 'query', 'headers'] as const).flatMap((location) =>
    Object.entries(request[location] ?? {}).map(([name, parameter]) => ({
      key: `${location}:${name}`,
      name,
      location,
      type: Array.isArray(parameter.schema.type)
        ? parameter.schema.type.join(' | ')
        : parameter.schema.type,
      required: !!parameter.required,
      description: parameter.schema.description || '-',
      parameter,
    })),
  )
})
function hasParameterDetails({ schema, default: defaultValue }: Parameter) {
  return (
    defaultValue !== undefined ||
    Object.keys(schema).some((key) => !['type', 'description'].includes(key))
  )
}

const parameterDetails = computed(() =>
  parameters.value.filter(({ parameter }) => hasParameterDetails(parameter)),
)
const parameterColumns = computed(() => [
  { title: t('common.name'), slotName: 'identity', width: 200, ellipsis: true, tooltip: true },

  { title: t('common.type'), dataIndex: 'type', width: 108, ellipsis: true, tooltip: true },

  { title: t('common.description'), dataIndex: 'description', ellipsis: true, tooltip: true },
])
const errorColumns = computed(() => [
  { title: t('catalog.httpStatus'), dataIndex: 'status', width: 104 },
  { title: t('catalog.code'), dataIndex: 'code', width: 160, ellipsis: true, tooltip: true },
  { title: t('routeForm.message'), dataIndex: 'message', ellipsis: true, tooltip: true },
])
</script>

<template>
  <PageView
    layout="editor"
    class="catalog-page"
    :title="props.heading.title"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions>
      <Dropdown
        v-if="apis.length"
        trigger="click"
        position="br"
      >
        <Button>{{ t('catalog.exportOpenApiDirectory') }}</Button>
        <template #content>
          <Doption @click="openAPIExport()">{{ t('catalog.downloadAllDocumentation') }}</Doption>
          <Doption
            v-if="selectedApi"
            @click="openAPIExport('product')"
          >
            {{ t('products.downloadProductOpenAPI', { name: selectedApi.product }) }}
          </Doption>
          <Doption
            v-if="selectedApi"
            @click="openAPIExport('group')"
          >
            {{
              t('products.downloadGroupOpenAPI', {
                name: selectedApi.group || t('catalog.otherApis'),
              })
            }}
          </Doption>
        </template>
      </Dropdown>
    </template>
    <Card
      :bordered="false"
      class="catalog-workspace"
    >
      <div
        ref="catalogLayout"
        class="catalog-layout"
        :class="{
          'catalog-layout--choosing': chooseOpen,
          'catalog-layout--with-example': showExampleColumn,
        }"
      >
        <aside
          class="catalog-sidebar"
          :aria-label="t('catalog.apiDocumentationNavigation')"
        >
          <Button
            class="catalog-choose"
            :aria-expanded="chooseOpen"
            :aria-controls="catalogListId"
            @click="chooseOpen = !chooseOpen"
            >{{ t('catalog.choose') }}</Button
          >
          <div
            :id="catalogListId"
            class="catalog-choices"
            :class="{ 'catalog-choices-open': chooseOpen }"
          >
            <InputSearch
              v-model="draftSearch"
              allow-clear
              :placeholder="t('catalog.searchApis')"
              :input-attrs="{ 'aria-label': t('catalog.searchApis') }"
              @search="applySearch"
              @clear="clearSearch"
            />
            <div
              v-if="matching.length"
              class="catalog-navigation-scroll workspace-scrollbar"
              role="region"
              :aria-label="t('catalog.apiDocumentationNavigation')"
              tabindex="0"
            >
              <section
                v-for="product in productSections"
                :key="product.id"
                class="catalog-product"
              >
                <h2>{{ product.name }}</h2>
                <nav
                  v-for="group in product.groups"
                  :key="group.key"
                  :aria-label="group.title"
                >
                  <button
                    type="button"
                    class="group-toggle"
                    :aria-expanded="openGroups.includes(group.key)"
                    @click="toggleGroup(group.key)"
                  >
                    <IconDown v-if="openGroups.includes(group.key)" /><IconRight v-else /><span>{{
                      group.title
                    }}</span
                    ><small>{{ group.entries.length }}</small>
                  </button>
                  <template v-if="openGroups.includes(group.key)">
                    <Tooltip
                      v-for="api in group.entries"
                      :key="api.id"
                      :content="api.name + ' · ' + api.method + ' ' + api.path"
                      position="right"
                    >
                      <button
                        type="button"
                        class="api-link"
                        :aria-current="selectedApi?.id === api.id ? 'true' : undefined"
                        @click="selectApi(api.id)"
                      >
                        <HttpMethod :method="api.method" /><span class="catalog-menu-name"
                          >{{ api.name }}<code v-if="showPath(api)">{{ api.path }}</code></span
                        >
                      </button></Tooltip
                    ></template
                  >
                </nav>
              </section>
            </div>
            <div
              v-else-if="search && selectedApi"
              class="catalog-search-empty"
              role="status"
            >
              <p>{{ t('apIs.noMatchingApis') }}</p>
              <Button
                type="text"
                @click="clearSearch"
                >{{ t('catalog.clearSearch') }}</Button
              >
            </div>
          </div>
        </aside>
        <article
          v-if="selectedApi"
          class="catalog-document workspace-scrollbar"
          :aria-labelledby="documentTitleId"
          tabindex="0"
        >
          <div class="document-heading">
            <div>
              <h2
                :id="documentTitleId"
                ref="selectedHeading"
                tabindex="-1"
              >
                {{ selectedApi.name }}
              </h2>
            </div>
            <div class="document-actions">
              <Button
                type="text"
                :href="'/manage/portal/catalog/' + selectedApi.id + '/openapi.json'"
                download="openapi.json"
                >{{ t('catalog.downloadOpenapi') }}</Button
              >
              <Button
                type="primary"
                @click="emit('debug', selectedApi.id ?? '')"
                >{{ t('catalog.openDebugger') }}</Button
              >
            </div>
          </div>
          <p class="endpoint">
            <HttpMethod :method="selectedApi.method" /><code>{{ selectedApi.path }}</code>
            <CopyButton
              :value="selectedApi.path"
              :name="t('routeForm.publicPath')"
            />
          </p>
          <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
          <section v-if="selectedApi.websocket_policy">
            <h3>WebSocket</h3>
            <p>{{ t('workspace.websocket.credentials') }}</p>
            <p>{{ t('workspace.websocket.protocol') }}</p>
            <Collapse
              :bordered="false"
              expand-icon-position="right"
              ><CollapseItem :header="t('workspace.websocket.client')">
                <SchemaTreeTable
                  :schema="selectedApi.websocket_policy.client_message"
                  :name="t('workspace.websocket.client')"
                />
                <CodePreview
                  :value="JSON.stringify(selectedApi.websocket_policy.client_message, null, 2)"
                  :title="t('catalog.jsonSchema')"
                /> </CollapseItem
            ></Collapse>
            <Collapse
              :bordered="false"
              expand-icon-position="right"
              ><CollapseItem :header="t('workspace.websocket.server')">
                <SchemaTreeTable
                  :schema="selectedApi.websocket_policy.server_message"
                  :name="t('workspace.websocket.server')"
                />
                <CodePreview
                  :value="JSON.stringify(selectedApi.websocket_policy.server_message, null, 2)"
                  :title="t('catalog.jsonSchema')"
                /> </CollapseItem
            ></Collapse>
          </section>
          <section v-if="selectedApi.consumer_version">
            <h3>{{ t('apiVersion.title') }}</h3>
            <p>
              <code>{{ selectedApi.consumer_version.version }}</code>
              · {{ t(versionState[selectedApi.consumer_version.state]) }}
            </p>
            <p v-if="selectedApi.consumer_version.sunset_at">
              {{ t('apiVersion.sunsetAt') }} {{ timestamp(selectedApi.consumer_version.sunset_at) }}
            </p>
            <h4 v-if="selectedApi.consumer_version.migration_guide">{{ t('apiVersion.guide') }}</h4>
            <p
              v-if="selectedApi.consumer_version.migration_guide"
              class="migration-guide"
            >
              {{ selectedApi.consumer_version.migration_guide }}
            </p>
            <Button
              v-if="replacement"
              type="text"
              @click="openCatalogOperation(replacement.id)"
              >{{ t('apiVersion.openReplacement') }}</Button
            >
          </section>
          <section v-if="groupMigrations.length">
            <h3>{{ t('apiVersion.groupMigration') }}</h3>
            <ul>
              <li
                v-for="operation in groupMigrations"
                :key="operation.id"
              >
                <Button
                  type="text"
                  @click="openCatalogOperation(operation.id)"
                >
                  {{ operation.name }} · {{ operation.consumer_version?.version }}
                </Button>
              </li>
            </ul>
          </section>

          <Tabs
            :key="selectedApi.id"
            v-model:active-key="documentTab"
            lazy-load
            destroy-on-hide
          >
            <TabPane
              key="request"
              :title="t('catalog.requestParameters')"
            >
              <TableScrollRegion
                v-if="parameters.length"
                :name="t('catalog.requestParameters')"
              >
                <Table
                  :columns="businessColumns(parameterColumns)"
                  :data="parameters"
                  row-key="key"
                  :scroll="{ x: 460 }"
                  :bordered="false"
                  :pagination="false"
                  size="small"
                >
                  <template #identity="{ record }"
                    ><code>{{ record.name }}</code
                    ><span
                      v-if="record.required"
                      class="required"
                      :aria-label="t('common.required')"
                    >
                      *</span
                    ><small class="location">{{ record.location }}</small></template
                  ></Table
                >
              </TableScrollRegion>
              <EmptyState v-else />
              <Collapse
                :bordered="false"
                expand-icon-position="right"
                v-if="parameterDetails.length"
                class="request-schema"
              >
                <CollapseItem
                  v-for="parameter in parameterDetails"
                  :key="parameter.key"
                  :header="parameter.location + ' · ' + parameter.name"
                >
                  <SchemaTreeTable
                    :schema="parameter.parameter.schema"
                    :name="parameter.name"
                    :required="parameter.required"
                  />
                  <p class="schema-note">{{ t('catalog.completeParameterDefinition') }}</p>
                  <CodePreview
                    :value="JSON.stringify(parameter.parameter, null, 2)"
                    :title="parameter.name"
                  />
                </CollapseItem>
              </Collapse>
              <section v-if="selectedApi.public_request.raw">
                <h3>{{ t('raw.pass') }}</h3>
                <p>{{ t('raw.requestBoundary') }}</p>
                <p>
                  {{ t('raw.uploadLimit', { bytes: selectedApi.public_request.raw.max_bytes }) }}
                </p>
                <code
                  v-for="media in selectedApi.public_request.raw.media_types"
                  :key="media"
                  >{{ media }}</code
                >
              </section>
              <section
                v-if="
                  selectedApi.public_request.format === 'json' &&
                  selectedApi.request_mode === 'passthrough'
                "
              >
                <h3>
                  {{ t('catalog.requestBody') }} ·
                  {{
                    t(
                      selectedApi.public_request.body_required
                        ? 'common.required'
                        : 'catalog.optional',
                    )
                  }}
                </h3>
                <p>{{ t('bodyMode.input') }}</p>
              </section>
              <template v-if="selectedApi.public_request.body">
                <h3>
                  {{ t('catalog.requestBody') }}
                  <code>{{
                    selectedApi.public_request.body_required
                      ? t('common.required')
                      : t('catalog.optional')
                  }}</code>
                </h3>
                <Tabs
                  :key="selectedApi.id"
                  default-active-key="schema"
                  lazy-load
                  destroy-on-hide
                >
                  <TabPane
                    key="schema"
                    :title="t('catalog.schema')"
                    ><SchemaTreeTable
                      :schema="selectedApi.public_request.body"
                      :name="t('catalog.requestBody')"
                      :required="!!selectedApi.public_request.body_required"
                  /></TabPane>
                  <TabPane
                    key="json"
                    :title="t('catalog.jsonSchema')"
                  >
                    <CodePreview
                      :value="JSON.stringify(selectedApi.public_request.body, null, 2)"
                      :title="t('catalog.jsonSchema')"
                    />
                  </TabPane>
                </Tabs>
              </template>
              <Collapse
                :bordered="false"
                expand-icon-position="right"
                class="request-schema"
                ><CollapseItem
                  key="request"
                  :header="t('catalog.completeRequestSchema')"
                >
                  <CodePreview
                    :value="JSON.stringify(selectedApi.public_request, null, 2)"
                    :title="t('catalog.jsonSchema')"
                  /> </CollapseItem
              ></Collapse>
            </TabPane>
            <TabPane
              key="response"
              :title="t('catalog.responseTab')"
            >
              <h3>
                {{ t('catalog.responseHttp') }}
                {{ selectedApi.success_statuses?.join(', ') ?? selectedApi.public_response.status }}
              </h3>
              <p
                v-if="
                  selectedApi.response_mode !== 'transform' &&
                  selectedApi.public_response.format === 'json'
                "
              >
                {{ t('bodyMode.output') }}
              </p>
              <p v-if="selectedApi.error_statuses?.length">
                {{ t('bodyMode.errors') }} · {{ selectedApi.error_statuses.join(', ') }}
              </p>
              <template v-if="selectedApi.public_response.mode === 'records'">
                <code>application/x-ndjson</code>
                <p>{{ t('stream.ndjsonHelp') }}</p>
                <p v-if="selectedApi.stream_policy?.completion === 'eof'">
                  {{ t('stream.eofCompletion') }}
                </p>
                <p v-if="selectedApi.stream_policy?.completion === 'record'">
                  {{ t('stream.recordCompletion') }}
                  <code
                    >{{ selectedApi.stream_policy.terminal_field }} =
                    {{ selectedApi.stream_policy.terminal_value }}</code
                  >
                </p>
              </template>
              <template v-if="selectedApi.public_response.mode === 'events'">
                <code>text/event-stream</code>
                <p>{{ t('catalog.streamHelp') }}</p>
                <template v-if="selectedApi.stream_policy?.resume === 'service_cursor'">
                  <p>{{ t('stream.cursorHelp') }}</p>
                  <p>
                    {{ t('stream.cursorRetention') }}
                    {{ selectedApi.stream_policy.cursor_retention_seconds }}
                  </p>
                </template>
                <p>
                  {{ t('stream.kind') }}
                  {{
                    selectedApi.stream_policy?.kind === 'finite'
                      ? t('stream.finite')
                      : t('stream.subscription')
                  }}
                </p>
                <p v-if="selectedApi.stream_policy?.completion_event">
                  {{ t('stream.completion') }}
                  <code>{{ selectedApi.stream_policy.completion_event }}</code>
                </p>
                <p v-if="selectedApi.stream_policy?.error_event">
                  {{ t('stream.errorEvent') }}
                  <code>{{ selectedApi.stream_policy.error_event }}</code>
                </p>
                <Collapse
                  :bordered="false"
                  expand-icon-position="right"
                >
                  <CollapseItem
                    v-for="(event, name) in selectedApi.public_response.events"
                    :key="name"
                    :header="name"
                  >
                    <SchemaTreeTable
                      :schema="event.schema"
                      :name="name"
                    />
                    <CodePreview
                      :value="JSON.stringify(event.schema, null, 2)"
                      :title="name"
                    />
                  </CollapseItem>
                </Collapse>
              </template>
              <section v-else-if="selectedApi.public_response.raw">
                <p>{{ t('raw.responseBoundary') }}</p>
                <p>
                  {{ t('raw.uploadLimit', { bytes: selectedApi.public_response.raw.max_bytes }) }}
                </p>
                <code
                  v-for="media in selectedApi.public_response.raw.media_types"
                  :key="media"
                  >{{ media }}</code
                >
              </section>
              <Tabs
                v-else-if="selectedApi.public_response.schema"
                default-active-key="schema"
                lazy-load
                destroy-on-hide
              >
                <TabPane
                  key="schema"
                  :title="t('catalog.schema')"
                  ><SchemaTreeTable
                    :schema="selectedApi.public_response.schema"
                    :name="t('catalog.responseTab')"
                /></TabPane>
                <TabPane
                  key="json"
                  :title="t('catalog.jsonSchema')"
                >
                  <CodePreview
                    :value="JSON.stringify(selectedApi.public_response.schema, null, 2)"
                    :title="t('catalog.jsonSchema')"
                  />
                </TabPane>
              </Tabs>
              <p v-else-if="selectedApi.response_mode === 'transform'">
                {{ t('catalog.theSuccessEnvelopeHasANullDataValue') }}
              </p>
            </TabPane>
            <TabPane
              key="errors"
              :title="t('catalog.errorCodes')"
            >
              <TableScrollRegion
                v-if="selectedApi.error_responses?.length"
                :name="t('catalog.errorCodes')"
                ><Table
                  :columns="businessColumns(errorColumns)"
                  :data="selectedApi.error_responses"
                  :scroll="{ x: 480 }"
                  :bordered="false"
                  :pagination="false"
                  size="small"
              /></TableScrollRegion>
              <EmptyState v-else />
            </TabPane>
            <TabPane
              key="example"
              :title="t('catalog.callExample')"
              v-if="!showExampleColumn"
            >
              <CatalogCallExample :api="selectedApi" />
            </TabPane>
          </Tabs>
          <Collapse
            :bordered="false"
            expand-icon-position="right"
            v-if="selectedApi.task"
            :key="'task-' + selectedApi.id"
            class="request-schema"
            ><CollapseItem :header="t('task.lifecycle')">
              <Descriptions
                v-bind="descriptionText"
                :column="1"
              >
                <DescriptionsItem :label="t('task.operation')">{{
                  selectedApi.task.role
                }}</DescriptionsItem>
                <DescriptionsItem :label="t('task.version')">{{
                  selectedApi.task.version
                }}</DescriptionsItem>
                <DescriptionsItem :label="t('catalog.statusDuration')"
                  ><span :title="selectedApi.task.status_retention_seconds + ' s'">{{
                    duration(selectedApi.task.status_retention_seconds)
                  }}</span></DescriptionsItem
                >
                <DescriptionsItem
                  v-if="selectedApi.task.result_retention_seconds != null"
                  :label="t('catalog.resultDuration')"
                  ><span :title="selectedApi.task.result_retention_seconds + ' s'">{{
                    duration(selectedApi.task.result_retention_seconds)
                  }}</span></DescriptionsItem
                >
              </Descriptions>
              <p>{{ t('task.boundary') }}</p>
              <p
                v-if="
                  selectedApi.task.role === 'submit' && selectedApi.task.file_input === 'reference'
                "
              >
                {{ t('task.fileReference') }}
              </p>
              <p
                v-if="
                  selectedApi.task.role === 'submit' &&
                  selectedApi.task.file_input === 'raw_sha256_atomic'
                "
              >
                {{ t('task.rawFileHelp') }}
              </p>
              <p>{{ t('task.semantics') }}</p>
              <p
                v-if="
                  selectedApi.task.role === 'submit' &&
                  relatedTasks.some(
                    (peer) =>
                      peer.task?.role === 'lookup' &&
                      peer.path === selectedApi?.call_policy?.idempotency?.result_path,
                  )
                "
              >
                {{ t('task.recoveryAvailable') }}
              </p> </CollapseItem
            ><CollapseItem
              v-if="relatedTasks.length"
              :header="t('task.related') + ' (' + relatedTasks.length + ')'"
              ><ul v-if="relatedTasks.length">
                <li
                  v-for="peer in relatedTasks"
                  :key="peer.id"
                >
                  <Button
                    type="text"
                    @click="openCatalogOperation(peer.id)"
                  >
                    {{ peer.name }} <code>{{ peer.method }} {{ peer.path }}</code>
                  </Button>
                </li>
              </ul>
            </CollapseItem></Collapse
          >
        </article>
        <div
          v-else
          class="catalog-empty"
        >
          <EmptyState />
          <p v-if="props.selected || !search">
            {{
              props.selected
                ? t('catalog.chooseAvailableApi')
                : t('catalog.contactYourPlatformAdministratorToGrantAccessTo')
            }}
          </p>
          <Button
            v-if="search"
            @click="clearSearch"
            >{{ t('catalog.clearSearch') }}</Button
          >
        </div>
        <aside
          v-if="showExampleColumn && selectedApi"
          class="catalog-example-column workspace-scrollbar"
          :aria-label="t('catalog.callExample')"
          tabindex="0"
        >
          <h3>{{ t('catalog.callExample') }}</h3>
          <CatalogCallExample :api="selectedApi" />
        </aside>
      </div>
    </Card>
  </PageView>
</template>

<style scoped>
.catalog-page > :deep(.page-view__body),
.catalog-workspace,
.catalog-workspace > :deep(.arco-card-body),
.catalog-sidebar,
.catalog-choices {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
}
.catalog-workspace,
.catalog-workspace > :deep(.arco-card-body),
.catalog-choices {
  flex: 1;
}
.catalog-workspace {
  container-type: inline-size;
}
.catalog-layout {
  display: grid;
  flex: 1;
  min-height: 0;
  grid-template-columns: clamp(240px, 28%, 320px) minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  column-gap: 24px;
}
.catalog-layout--with-example {
  grid-template-columns: clamp(260px, 18%, 300px) minmax(0, 1fr) clamp(360px, 31%, 520px);
}
.catalog-choose {
  display: none;
}
.catalog-sidebar {
  border-inline-end: 1px solid var(--color-border-2);
  padding-inline-end: 12px;
}
.catalog-choices {
  gap: 8px;
}
.catalog-choices > :deep(.arco-input-wrapper) {
  flex-shrink: 0;
}
.catalog-navigation-scroll {
  flex: 1;
  min-height: 0;
  overflow: auto;
  overscroll-behavior: contain;
}
.catalog-navigation-scroll nav + nav {
  margin-top: 12px;
}
.catalog-product + .catalog-product {
  margin-block-start: 16px;
}
.catalog-product h2 {
  padding: 4px 8px;
  font-size: 14px;
  line-height: 22px;
  font-weight: 500;
  overflow-wrap: anywhere;
}
.group-toggle,
.api-link {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  border: 0;
  background: transparent;
  min-height: 38px;
  cursor: pointer;
  color: var(--color-text-2);
  font: inherit;
  text-align: start;
  padding: 6px 12px;
}
.group-toggle {
  color: var(--color-text-1);
  padding-inline: 4px;
}
.group-toggle small {
  margin-inline-start: auto;
  color: var(--color-text-2);
}
.api-link > .method {
  flex: 0 0 48px;
}
.api-link:hover,
.group-toggle:hover {
  background: var(--color-fill-1);
}
.api-link[aria-current] {
  background: var(--color-fill-2);
  color: rgb(var(--primary-6));
}
.required {
  color: rgb(var(--danger-6));
}
.location {
  display: block;
  color: var(--color-text-2);
  margin-top: 4px;
}
.catalog-document ul {
  list-style: none;
  padding: 0;
}
.catalog-document li button {
  height: auto;
  white-space: normal;
  text-align: start;
  padding: 8px;
}
.catalog-document li code {
  color: var(--color-text-2);
  margin-left: 12px;
  overflow-wrap: anywhere;
}
.catalog-menu-name,
.catalog-menu-name code {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  line-height: 20px;
}
.catalog-menu-name code {
  font-size: 12px;
  color: var(--color-text-2);
}
.catalog-document > p {
  max-width: min(85ch, 800px);
  margin: 0 0 24px;
  line-height: 1.7;
}
.catalog-search-empty {
  margin: 8px 0;
  color: var(--color-text-2);
}
.catalog-document,
.catalog-example-column {
  min-width: 0;
  min-height: 0;
  overflow: auto;
  overscroll-behavior: contain;
  overflow-wrap: anywhere;
}
.catalog-example-column {
  border-inline-start: 1px solid var(--color-border-2);
  padding-inline-start: 16px;
}
.catalog-example-column h3 {
  margin: 0 0 8px;
}
.catalog-empty {
  align-self: start;
  text-align: center;
  padding: 48px 20px;
  color: var(--color-text-2);
}
.catalog-empty p {
  margin: 8px 0 16px;
}
.document-heading,
.document-actions,
.endpoint {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.document-heading {
  justify-content: space-between;
}
.document-heading > div {
  min-width: 0;
  max-width: 100%;
}
.document-heading h2 {
  margin: 0;
  font-size: 18px;
  line-height: 26px;
  font-weight: 500;
  color: var(--color-text-1);
}
.document-heading p {
  color: var(--color-text-2);
  margin: 4px 0 0;
}
.catalog-document h3 {
  margin: 24px 0 12px;
}
.endpoint {
  margin: 12px 0 16px;
}
.request-schema {
  margin-top: 20px;
}
.schema-note {
  color: var(--color-text-2);
  margin: 12px 0 8px;
}
@container (max-width: 700px) {
  .catalog-layout {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto minmax(0, 1fr);
    row-gap: 10px;
  }
  .catalog-layout--choosing {
    grid-template-rows: minmax(0, 1fr);
  }
  .catalog-layout--choosing .catalog-document,
  .catalog-layout--choosing .catalog-empty,
  .catalog-choices:not(.catalog-choices-open) {
    display: none;
  }
  .catalog-choose {
    display: inline-flex;
    align-self: flex-start;
  }
  .catalog-choices {
    margin-top: 8px;
  }
  .catalog-sidebar {
    border: 0;
    padding: 0;
  }
}
</style>
