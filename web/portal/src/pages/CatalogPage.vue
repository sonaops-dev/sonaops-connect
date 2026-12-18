<script setup lang="ts">
import { useSearch } from '../../../shared/src/useSearch'
import CopyButton from '../../../shared/src/CopyButton.vue'
import CodePreview from '../../../shared/src/CodePreview.vue'
import TableScrollRegion from '../../../shared/src/TableScrollRegion.vue'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, ref, useId, watch } from 'vue'
import {
  Button,
  Card,
  Collapse,
  CollapseItem,
  InputSearch,
  SubMenu,
  Menu,
  MenuItem,
  Table,
  TabPane,
  Tabs,
  Tag,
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
  apis.value.filter((api) => matches([api.name, api.path, api.group, api.method])),
)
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
const selectedApi = computed(() =>
  props.selected ? apis.value.find((api) => api.id === props.selected) : apis.value[0],
)
watch(
  () => selectedApi.value?.id,
  () => {
    documentTab.value = 'request'
  },
)
watch(showExampleColumn, (visible) => {
  if (visible && documentTab.value === 'example') documentTab.value = 'request'
})
watch(
  [selectedApi, search],
  ([api, query]) => {
    const currentGroup = grouped.value.find((group) => group.key === 'group:' + api?.group_id)
    const initialGroup = currentGroup ?? grouped.value[0]
    if (query) openGroups.value = initialGroup ? [initialGroup.key] : []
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
function shellWord(value: string) {
  return "'" + value.replaceAll("'", "'\"'\"'") + "'"
}
const requestExample = computed(() => {
  const api = selectedApi.value
  if (!api) return ''
  const request = api.public_request
  const path = api.path.replace(/\{([^}]+)\}/g, (_, name) => encodeURIComponent(name.toUpperCase()))
  const query = new URLSearchParams()
  for (const [name, parameter] of Object.entries(request.query ?? {})) {
    if (parameter.required) query.set(name, 'VALUE')
  }
  if (api.websocket_policy) {
    const headers = Object.entries(request.headers ?? {})
      .filter(([, field]) => field.required)
      .map(([name]) => '-H ' + shellWord(name + ': VALUE'))
    return [
      'websocat -t -H "Authorization: Bearer $ACCESS_TOKEN"',
      ...headers,
      '"$WEBSOCKET_ORIGIN"' + shellWord(path + (query.size ? '?' + query : '')),
    ].join(' \\\n  ')
  }
  const records = api.public_response.mode === 'records'
  const streaming = api.public_response.mode !== 'single'
  const accept = records
    ? 'application/x-ndjson'
    : streaming
      ? 'text/event-stream'
      : api.public_response.raw?.media_types.join(', ') || 'application/json'
  const lines = [
    'curl' + (streaming ? ' --no-buffer' : '') + ' --request ' + shellWord(api.method),
    '--url "$API_ORIGIN"' + shellWord(path + (query.size ? '?' + query : '')),
    '--header "Authorization: Bearer $ACCESS_TOKEN"',
    '--header ' + shellWord('Accept: ' + accept),
  ]
  if (api.call_policy?.idempotency) lines.push("--header 'Idempotency-Key: ORIGINAL_KEY'")
  for (const [name, parameter] of Object.entries(request.headers ?? {})) {
    if (parameter.required) lines.push('--header ' + shellWord(name + ': VALUE'))
  }
  if (api.task?.file_input === 'raw_sha256_atomic')
    lines.push("--header 'Content-Digest: sha-256=:BASE64_SHA256:'")
  if (request.raw) {
    const type = request.raw.media_types[0]
    const boundary = type === 'multipart/form-data' ? '; boundary=EXACT_BODY_BOUNDARY' : ''
    lines.push(
      '--header ' + shellWord('Content-Type: ' + type + boundary),
      '--data-binary @body.bin',
    )
  } else if (request.body) {
    lines.push("--header 'Content-Type: application/json'", '--data-binary @request.json')
  }
  return lines.join(' \\' + '\n  ')
})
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
  { title: t('common.name'), dataIndex: 'name', width: 180, ellipsis: true, tooltip: true },
  { title: t('catalog.location'), dataIndex: 'location', width: 96 },
  { title: t('common.type'), dataIndex: 'type', width: 108, ellipsis: true, tooltip: true },
  { title: t('common.required'), slotName: 'required', width: 96 },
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
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions>
      <Button
        v-if="apis.length"
        href="/manage/portal/openapi.json"
        download="openapi.json"
        >{{ t('catalog.downloadAllDocumentation') }}</Button
      >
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
          'catalog-layout--with-example': showExampleColumn && requestExample,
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
              search-button
              :button-text="t('common.search')"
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
              <Menu
                v-model:open-keys="openGroups"
                :selected-keys="selectedApi?.id ? [selectedApi.id] : []"
                @menu-item-click="(key: string) => selectApi(String(key))"
              >
                <SubMenu
                  v-for="group in grouped"
                  :key="group.key"
                >
                  <template #title>
                    <span
                      role="button"
                      tabindex="0"
                      :aria-expanded="openGroups.includes(group.key)"
                      @keydown.enter.prevent.stop="toggleGroup(group.key)"
                      @keydown.space.prevent.stop="toggleGroup(group.key)"
                      >{{ group.title }}</span
                    >
                  </template>
                  <template v-if="openGroups.includes(group.key)">
                    <MenuItem
                      v-for="api in group.entries"
                      :key="api.id"
                      :title="api.name"
                      role="button"
                      tabindex="0"
                      :aria-current="selectedApi?.id === api.id ? 'true' : undefined"
                      @keydown.enter.prevent.stop="selectApi(api.id)"
                      @keydown.space.prevent.stop="selectApi(api.id)"
                    >
                      <template #icon>
                        <Tag
                          class="catalog-method"
                          size="small"
                          >{{ api.method }}</Tag
                        >
                      </template>
                      <span class="catalog-menu-name">{{ api.name }}</span>
                    </MenuItem>
                  </template>
                </SubMenu>
              </Menu>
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
              <p v-if="selectedApi.group">{{ selectedApi.group }}</p>
            </div>
            <div class="document-actions">
              <Button
                :href="'/manage/portal/catalog/' + selectedApi.id + '/openapi.json'"
                download="openapi.json"
                >{{ t('catalog.downloadOpenapi') }}</Button
              >
              <Button
                v-if="!selectedApi.websocket_policy"
                type="primary"
                @click="emit('debug', selectedApi.id ?? '')"
                >{{ t('catalog.openDebugger') }}</Button
              >
            </div>
          </div>
          <p class="endpoint">
            <Tag :color="selectedApi.method === 'GET' ? 'green' : 'arcoblue'">{{
              selectedApi.method
            }}</Tag
            ><code>{{ selectedApi.path }}</code>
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
            <details>
              <summary>{{ t('workspace.websocket.client') }}</summary>
              <SchemaTreeTable
                :schema="selectedApi.websocket_policy.client_message"
                :name="t('workspace.websocket.client')"
              />
              <CodePreview
                :value="JSON.stringify(selectedApi.websocket_policy.client_message, null, 2)"
                :title="t('catalog.jsonSchema')"
              />
            </details>
            <details>
              <summary>{{ t('workspace.websocket.server') }}</summary>
              <SchemaTreeTable
                :schema="selectedApi.websocket_policy.server_message"
                :name="t('workspace.websocket.server')"
              />
              <CodePreview
                :value="JSON.stringify(selectedApi.websocket_policy.server_message, null, 2)"
                :title="t('catalog.jsonSchema')"
              />
            </details>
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
          <section v-if="selectedApi.task">
            <h3>{{ t('task.lifecycle') }}</h3>
            <p>{{ t('task.boundary') }}</p>
            <p v-if="selectedApi.task.file_input === 'reference'">{{ t('task.fileReference') }}</p>
            <p v-if="selectedApi.task.file_input === 'raw_sha256_atomic'">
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
            </p>
            <p>
              {{ t('task.operation') }}: <code>{{ selectedApi.task.role }}</code> ·
              {{ t('task.version') }} <code>{{ selectedApi.task.version }}</code>
            </p>
            <p>
              {{ t('task.statusRetention') }} {{ selectedApi.task.status_retention_seconds }}
              <template v-if="selectedApi.task.result_retention_seconds">
                · {{ t('task.resultRetention') }} {{ selectedApi.task.result_retention_seconds }}
              </template>
            </p>
            <h4 v-if="relatedTasks.length">{{ t('task.related') }}</h4>
            <ul v-if="relatedTasks.length">
              <li
                v-for="peer in relatedTasks"
                :key="peer.id"
              >
                <Button
                  type="text"
                  @click="openCatalogOperation(peer.id)"
                >
                  {{ peer.name }} · {{ peer.method }} {{ peer.path }}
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
                  stripe
                  :columns="parameterColumns"
                  :data="parameters"
                  row-key="key"
                  :scroll="{ x: 640 }"
                  :bordered="false"
                  :pagination="false"
                  size="small"
                >
                  <template #required="{ record }"
                    ><Tag :color="record.required ? 'orangered' : 'gray'">{{
                      record.required ? t('common.required') : t('catalog.optional')
                    }}</Tag></template
                  >
                </Table>
              </TableScrollRegion>
              <EmptyState v-else />
              <Collapse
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
                <Tag
                  v-for="media in selectedApi.public_request.raw.media_types"
                  :key="media"
                  >{{ media }}</Tag
                >
              </section>
              <template v-if="selectedApi.public_request.body">
                <h3>
                  {{ t('catalog.requestBody') }}
                  <Tag>{{
                    selectedApi.public_request.body_required
                      ? t('common.required')
                      : t('catalog.optional')
                  }}</Tag>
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
              <Collapse class="request-schema"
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
              <h3>{{ t('catalog.responseHttp') }} {{ selectedApi.public_response.status }}</h3>
              <template v-if="selectedApi.public_response.mode === 'records'">
                <Tag>application/x-ndjson</Tag>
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
                <Tag>text/event-stream</Tag>
                <p>{{ t('catalog.streamHelp') }}</p>
                <template v-if="selectedApi.stream_policy?.resume === 'upstream_cursor'">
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
                <Collapse>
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
                <Tag
                  v-for="media in selectedApi.public_response.raw.media_types"
                  :key="media"
                  >{{ media }}</Tag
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
              <p v-else>{{ t('catalog.theSuccessEnvelopeHasANullDataValue') }}</p>
            </TabPane>
            <TabPane
              key="errors"
              :title="t('catalog.errorCodes')"
            >
              <TableScrollRegion
                v-if="selectedApi.error_responses?.length"
                :name="t('catalog.errorCodes')"
                ><Table
                  stripe
                  :columns="errorColumns"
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
              v-if="requestExample && !showExampleColumn"
            >
              <CatalogCallExample :value="requestExample" />
            </TabPane>
          </Tabs>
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
          v-if="showExampleColumn && requestExample"
          class="catalog-example-column workspace-scrollbar"
          :aria-label="t('catalog.callExample')"
          tabindex="0"
        >
          <h3>{{ t('catalog.callExample') }}</h3>
          <CatalogCallExample :value="requestExample" />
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
  grid-template-columns: 240px minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr);
  column-gap: 16px;
}
.catalog-layout--with-example {
  grid-template-columns: 240px minmax(0, 1fr) minmax(270px, min(30%, 380px));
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
.catalog-navigation-scroll :deep(.arco-menu-icon) {
  display: flex;
}
.catalog-method {
  width: 58px;
  justify-content: center;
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
  font-size: 16px;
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
  font-size: 20px;
}
.document-heading p {
  color: var(--color-text-3);
  margin: 4px 0 0;
}
.catalog-document h3 {
  margin: 24px 0 12px;
  font-size: 16px;
}
.endpoint {
  margin: 16px 0;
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
