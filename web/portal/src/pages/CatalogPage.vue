<script setup lang="ts">
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import TablePagination from '../../../shared/src/TablePagination.vue'
import TableScrollRegion from '../../../shared/src/TableScrollRegion.vue'
import { t } from '../../../shared/src/locale'
import { computed, nextTick, ref, watch } from 'vue'
import {
  Button,
  Card,
  Collapse,
  CollapseItem,
  Input,
  Menu,
  MenuItem,
  MenuItemGroup,
  Table,
  TabPane,
  Tabs,
  Tag,
  Tree,
} from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import PageView from '../../../shared/src/PageView.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { PublicAPI, Schema } from '../../../shared/src/api'
import { portal } from '../portalAPI'
import { taskPeers } from '../taskOperations'
import { timestamp } from '../../../shared/src/api'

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
const catalogPage = ref(1)
const catalogPageSize = ref(10)
const chooseOpen = ref(false)
const selectedHeading = ref<HTMLElement>()
watch(search, () => {
  catalogPage.value = 1
})
watch(
  () => matching.value.length,
  (length) => {
    catalogPage.value = Math.min(
      catalogPage.value,
      Math.max(1, Math.ceil(length / catalogPageSize.value)),
    )
  },
)
const grouped = computed(() => {
  const groups = new Map<string, PublicAPI[]>()
  for (const api of matching.value.slice(
    (catalogPage.value - 1) * catalogPageSize.value,
    catalogPage.value * catalogPageSize.value,
  )) {
    const group = api.group || t('catalog.otherApis')
    groups.set(group, [...(groups.get(group) ?? []), api])
  }
  return [...groups.entries()]
})
const selectedApi = computed(() =>
  props.selected ? apis.value.find((api) => api.id === props.selected) : apis.value[0],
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
function selectApi(id: string) {
  if (!id) return
  const shouldFocus = chooseOpen.value
  chooseOpen.value = false
  emit('selectApi', id)
  if (shouldFocus) void nextTick(() => selectedHeading.value?.focus())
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
interface SchemaNode {
  key: string
  title: string
  children?: SchemaNode[]
}
function schemaNodes(
  schema: Schema,
  name = 'root',
  path: string[] = [],
  required = false,
): SchemaNode {
  const type = Array.isArray(schema.type) ? schema.type.join(' | ') : schema.type
  const children = Object.entries(schema.properties ?? {}).map(([key, value]) =>
    schemaNodes(value, key, [...path, 'properties', key], schema.required?.includes(key) ?? false),
  )
  if (schema.items) children.push(schemaNodes(schema.items, 'items', [...path, 'items']))
  const details = [
    type,
    required ? 'required' : '',
    schema.format || '',
    schema.description || '',
  ].filter(Boolean)
  return { key: JSON.stringify(path), title: `${name} · ${details.join(' · ')}`, children }
}
const parameterColumns = computed(() => [
  { title: t('common.name'), dataIndex: 'name' },
  { title: t('catalog.location'), dataIndex: 'location' },
  { title: t('common.type'), dataIndex: 'type' },
  { title: t('common.required'), slotName: 'required' },
  { title: t('common.description'), dataIndex: 'description' },
])
const errorColumns = computed(() => [
  { title: t('catalog.httpStatus'), dataIndex: 'status' },
  { title: t('catalog.code'), dataIndex: 'code' },
  { title: t('routeForm.message'), dataIndex: 'message' },
])
</script>

<template>
  <PageView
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
      <div class="catalog-layout">
        <aside
          class="catalog-sidebar"
          :aria-label="t('catalog.apiDocumentationNavigation')"
        >
          <Button
            class="catalog-choose"
            :aria-expanded="chooseOpen"
            @click="chooseOpen = !chooseOpen"
            >{{ t('catalog.choose') }}</Button
          >
          <div
            class="catalog-choices"
            :class="{ 'catalog-choices-open': chooseOpen }"
          >
            <SearchForm
              class="catalog-search"
              @search="applySearch"
            >
              <Input
                v-model="draftSearch"
                allow-clear
                :placeholder="t('catalog.searchApis')"
                :input-attrs="{ 'aria-label': t('catalog.searchApis') }"
              />
            </SearchForm>
            <Menu
              v-if="matching.length"
              :selected-keys="selectedApi?.id ? [selectedApi.id] : []"
              @menu-item-click="(key: string) => selectApi(String(key))"
            >
              <MenuItemGroup
                v-for="[group, entries] in grouped"
                :key="group"
                :title="group"
              >
                <MenuItem
                  v-for="api in entries"
                  :key="api.id"
                  :title="api.name"
                >
                  <span class="catalog-menu-item"
                    ><Tag
                      size="small"
                      color="arcoblue"
                      >{{ api.method }}</Tag
                    >
                    <span>{{ api.name }}</span></span
                  >
                </MenuItem>
              </MenuItemGroup>
            </Menu>
            <TablePagination
              v-if="matching.length"
              v-model:page="catalogPage"
              v-model:page-size="catalogPageSize"
              :total="matching.length"
            />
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
          class="catalog-document"
        >
          <div class="document-heading">
            <div>
              <h2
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
          </p>
          <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
          <section v-if="selectedApi.websocket_policy">
            <h3>WebSocket</h3>
            <p>{{ t('workspace.websocket.credentials') }}</p>
            <p>{{ t('workspace.websocket.protocol') }}</p>
            <details>
              <summary>{{ t('workspace.websocket.client') }}</summary>
              <pre class="code-block">{{
                JSON.stringify(selectedApi.websocket_policy.client_message, null, 2)
              }}</pre>
            </details>
            <details>
              <summary>{{ t('workspace.websocket.server') }}</summary>
              <pre class="code-block">{{
                JSON.stringify(selectedApi.websocket_policy.server_message, null, 2)
              }}</pre>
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
                <button
                  type="button"
                  @click="openCatalogOperation(peer.id)"
                >
                  {{ peer.method }} {{ peer.path }}
                </button>
              </li>
            </ul>
          </section>
          <details v-if="requestExample">
            <summary>{{ t('catalog.callExample') }}</summary>
            <p>{{ t('catalog.callExampleHelp') }}</p>
            <pre class="code-block">{{ requestExample }}</pre>
          </details>
          <h3>{{ t('catalog.requestParameters') }}</h3>
          <TableScrollRegion
            v-if="parameters.length"
            :name="t('catalog.requestParameters')"
          >
            <Table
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
            v-if="parameters.length"
            class="request-schema"
          >
            <CollapseItem
              v-for="parameter in parameters"
              :key="parameter.key"
              :header="parameter.location + ' · ' + parameter.name + ' schema'"
            >
              <Tree
                :data="[schemaNodes(parameter.parameter.schema, parameter.name)]"
                default-expand-all
              />
              <p class="schema-note">{{ t('catalog.completeParameterDefinition') }}</p>
              <pre class="code-block">{{ JSON.stringify(parameter.parameter, null, 2) }}</pre>
            </CollapseItem>
          </Collapse>
          <section v-if="selectedApi.public_request.raw">
            <h3>{{ t('raw.pass') }}</h3>
            <p>{{ t('raw.requestBoundary') }}</p>
            <p>{{ t('raw.uploadLimit', { bytes: selectedApi.public_request.raw.max_bytes }) }}</p>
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
            >
              <TabPane
                key="schema"
                :title="t('catalog.schema')"
                ><Tree
                  :data="[schemaNodes(selectedApi.public_request.body)]"
                  default-expand-all
              /></TabPane>
              <TabPane
                key="json"
                :title="t('catalog.jsonSchema')"
              >
                <pre class="code-block">{{
                  JSON.stringify(selectedApi.public_request.body, null, 2)
                }}</pre>
              </TabPane>
            </Tabs>
          </template>
          <Collapse class="request-schema"
            ><CollapseItem
              key="request"
              :header="t('catalog.completeRequestSchema')"
            >
              <pre class="code-block">{{
                JSON.stringify(selectedApi.public_request, null, 2)
              }}</pre>
            </CollapseItem></Collapse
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
              {{ t('stream.errorEvent') }} <code>{{ selectedApi.stream_policy.error_event }}</code>
            </p>
            <Collapse>
              <CollapseItem
                v-for="(event, name) in selectedApi.public_response.events"
                :key="name"
                :header="name"
              >
                <Tree
                  :data="[schemaNodes(event.schema)]"
                  default-expand-all
                />
                <pre class="code-block">{{ JSON.stringify(event.schema, null, 2) }}</pre>
              </CollapseItem>
            </Collapse>
          </template>
          <section v-else-if="selectedApi.public_response.raw">
            <p>{{ t('raw.responseBoundary') }}</p>
            <p>{{ t('raw.uploadLimit', { bytes: selectedApi.public_response.raw.max_bytes }) }}</p>
            <Tag
              v-for="media in selectedApi.public_response.raw.media_types"
              :key="media"
              >{{ media }}</Tag
            >
          </section>
          <Tabs
            v-else-if="selectedApi.public_response.schema"
            default-active-key="schema"
          >
            <TabPane
              key="schema"
              :title="t('catalog.schema')"
              ><Tree
                :key="selectedApi.id"
                :data="[schemaNodes(selectedApi.public_response.schema)]"
                default-expand-all
            /></TabPane>
            <TabPane
              key="json"
              :title="t('catalog.jsonSchema')"
            >
              <pre class="code-block">{{
                JSON.stringify(selectedApi.public_response.schema, null, 2)
              }}</pre>
            </TabPane>
          </Tabs>
          <p v-else>{{ t('catalog.theSuccessEnvelopeHasANullDataValue') }}</p>
          <template v-if="selectedApi.error_responses?.length"
            ><h3>{{ t('catalog.errorCodes') }}</h3>
            <TableScrollRegion :name="t('catalog.errorCodes')"
              ><Table
                :columns="errorColumns"
                :data="selectedApi.error_responses"
                :scroll="{ x: 480 }"
                :bordered="false"
                :pagination="false"
                size="small" /></TableScrollRegion
          ></template>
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
      </div>
    </Card>
  </PageView>
</template>

<style scoped>
.catalog-workspace {
  container-type: inline-size;
}
.catalog-layout {
  display: grid;
  grid-template-columns: 240px minmax(0, 1fr);
  gap: 24px;
}
.catalog-choose {
  display: none;
}
.catalog-sidebar {
  min-width: 0;
  border-right: 1px solid var(--color-border-2);
  padding-right: 16px;
}
.catalog-search {
  display: flex;
  gap: 8px;
}
.catalog-sidebar :deep(.arco-menu) {
  margin-top: 12px;
}
.catalog-sidebar :deep(.arco-menu-item),
.catalog-sidebar :deep(.arco-menu-group-title) {
  height: auto;
  min-height: 40px;
  line-height: 1.4;
  white-space: normal;
  overflow-wrap: anywhere;
}
.catalog-sidebar :deep(.arco-menu-item-inner) {
  min-width: 0;
  width: 100%;
  white-space: normal;
}
.catalog-search-empty {
  margin-top: 16px;
  color: var(--color-text-2);
}
.catalog-menu-item {
  display: flex;
  vertical-align: middle;
  gap: 8px;
  align-items: center;
  min-width: 0;
  overflow-wrap: anywhere;
}
.catalog-menu-item :deep(.arco-tag) {
  flex: none;
}
.catalog-document {
  min-width: 0;
  overflow-wrap: anywhere;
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
  .catalog-choose {
    display: inline-flex;
  }
  .catalog-choices:not(.catalog-choices-open) {
    display: none;
  }
  .catalog-choices {
    margin-top: 12px;
  }
  .catalog-layout {
    grid-template-columns: 1fr;
  }
  .catalog-sidebar {
    border-right: 0;
    border-bottom: 1px solid var(--color-border-2);
    padding: 0 0 16px;
  }
}
</style>
