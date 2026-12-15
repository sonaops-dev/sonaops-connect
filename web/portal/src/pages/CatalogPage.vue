<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, Card, Collapse, CollapseItem, Empty, InputSearch, Menu, MenuItem, MenuItemGroup, Table, TabPane, Tabs, Tag, Tree } from '@arco-design/web-vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
import type { PublicAPI, Schema } from '../../../shared/src/api'
import { portal } from '../portalAPI'

const props = defineProps<{ heading: PageHeading }>()
const emit = defineEmits<{ debug: [id: string] }>()
const { data: apis, busy, error, refresh } = usePageData(() => portal.list<PublicAPI>('catalog'), [])
const search = ref('')
const selectedID = ref('')
const matching = computed(() => {
  const query = search.value.trim().toLocaleLowerCase()
  return apis.value.filter((api) => [api.name, api.path, api.group, api.method].some((value) => value?.toLocaleLowerCase().includes(query)))
})
const grouped = computed(() => {
  const groups = new Map<string, PublicAPI[]>()
  for (const api of matching.value) {
    const group = api.group || 'Other APIs'
    groups.set(group, [...(groups.get(group) ?? []), api])
  }
  return [...groups.entries()]
})
const selectedApi = computed(() => matching.value.find((api) => api.id === selectedID.value) ?? matching.value[0])
watch(selectedApi, (api) => { selectedID.value = api?.id ?? '' }, { immediate: true })
const parameters = computed(() => {
  const request = selectedApi.value?.public_request
  if (!request) return []
  return (['path', 'query', 'headers'] as const).flatMap((location) =>
    Object.entries(request[location] ?? {}).map(([name, parameter]) => ({
      key: `${location}:${name}`, name, location, type: Array.isArray(parameter.schema.type) ? parameter.schema.type.join(' | ') : parameter.schema.type,
      required: !!parameter.required, description: parameter.schema.description || '—', parameter,
    })),
  )
})
interface SchemaNode { key: string; title: string; children?: SchemaNode[] }
function schemaNodes(schema: Schema, name = 'root', path: string[] = [], required = false): SchemaNode {
  const type = Array.isArray(schema.type) ? schema.type.join(' | ') : schema.type
  const children = Object.entries(schema.properties ?? {}).map(([key, value]) =>
    schemaNodes(value, key, [...path, 'properties', key], schema.required?.includes(key) ?? false),
  )
  if (schema.items) children.push(schemaNodes(schema.items, 'items', [...path, 'items']))
  const details = [type, required ? 'required' : '', schema.format || '', schema.description || ''].filter(Boolean)
  return { key: JSON.stringify(path), title: `${name} · ${details.join(' · ')}`, children }
}
const parameterColumns = [
  { title: 'Name', dataIndex: 'name' }, { title: 'Location', dataIndex: 'location' },
  { title: 'Type', dataIndex: 'type' }, { title: 'Required', slotName: 'required' },
  { title: 'Description', dataIndex: 'description' },
]
const errorColumns = [{ title: 'HTTP status', dataIndex: 'status' }, { title: 'Code', dataIndex: 'code' }, { title: 'Message', dataIndex: 'message' }]
</script>

<template>
  <PageView :title="props.heading.title" :description="props.heading.description" :busy="busy" :error="error" :reload="refresh">
    <template #actions>
      <Button v-if="apis.length" href="/manage/portal/openapi.json" download="openapi.json">Download all documentation</Button>
    </template>
    <Card :bordered="false" class="catalog-workspace">
      <div class="catalog-layout">
        <aside class="catalog-sidebar" aria-label="API documentation navigation">
          <InputSearch v-model="search" allow-clear placeholder="Search APIs" :input-attrs="{ 'aria-label': 'Search APIs' }" />
          <Menu v-if="matching.length" :selected-keys="[selectedID]" @menu-item-click="(key: string) => selectedID = String(key)">
            <MenuItemGroup v-for="[group, entries] in grouped" :key="group" :title="group">
              <MenuItem v-for="api in entries" :key="api.id" :title="api.name">
                <span class="catalog-menu-item"><Tag size="small" :color="api.method === 'GET' ? 'green' : 'arcoblue'">{{ api.method }}</Tag> {{ api.name }}</span>
              </MenuItem>
            </MenuItemGroup>
          </Menu>
          <Empty v-else :description="search ? 'No matching APIs' : 'No available APIs'" />
        </aside>
        <article v-if="selectedApi" class="catalog-document">
          <div class="document-heading">
            <div><h2>{{ selectedApi.name }}</h2><p v-if="selectedApi.group">{{ selectedApi.group }}</p></div>
            <div class="document-actions">
              <Button :href="'/manage/portal/catalog/' + selectedApi.id + '/openapi.json'" download="openapi.json">Download OpenAPI</Button>
              <Button type="primary" @click="emit('debug', selectedApi.id ?? '')">Open debugger</Button>
            </div>
          </div>
          <p class="endpoint"><Tag :color="selectedApi.method === 'GET' ? 'green' : 'arcoblue'">{{ selectedApi.method }}</Tag><code>{{ selectedApi.path }}</code></p>
          <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
          <h3>Request parameters</h3>
          <Table v-if="parameters.length" :columns="parameterColumns" :data="parameters" row-key="key" :scroll="{ x: 640 }" :bordered="false" :pagination="false" size="small">
            <template #required="{ record }"><Tag :color="record.required ? 'orangered' : 'gray'">{{ record.required ? 'Required' : 'Optional' }}</Tag></template>
          </Table>
          <Empty v-else description="No request parameters" />
          <Collapse v-if="parameters.length" class="request-schema">
            <CollapseItem v-for="parameter in parameters" :key="parameter.key" :header="parameter.location + ' · ' + parameter.name + ' schema'">
              <Tree :data="[schemaNodes(parameter.parameter.schema, parameter.name)]" default-expand-all />
              <p class="schema-note">Complete parameter definition</p>
              <pre class="code-block">{{ JSON.stringify(parameter.parameter, null, 2) }}</pre>
            </CollapseItem>
          </Collapse>
          <template v-if="selectedApi.public_request.body">
            <h3>Request body <Tag>{{ selectedApi.public_request.body_required ? 'Required' : 'Optional' }}</Tag></h3>
            <Tabs :key="selectedApi.id" default-active-key="schema">
              <TabPane key="schema" title="Schema"><Tree :data="[schemaNodes(selectedApi.public_request.body)]" default-expand-all /></TabPane>
              <TabPane key="json" title="JSON schema"><pre class="code-block">{{ JSON.stringify(selectedApi.public_request.body, null, 2) }}</pre></TabPane>
            </Tabs>
          </template>
          <Collapse class="request-schema"><CollapseItem key="request" header="Complete request schema"><pre class="code-block">{{ JSON.stringify(selectedApi.public_request, null, 2) }}</pre></CollapseItem></Collapse>
          <h3>Response · HTTP {{ selectedApi.public_response.status }}</h3>
          <Tabs v-if="selectedApi.public_response.schema" default-active-key="schema">
            <TabPane key="schema" title="Schema"><Tree :key="selectedApi.id" :data="[schemaNodes(selectedApi.public_response.schema)]" default-expand-all /></TabPane>
            <TabPane key="json" title="JSON schema"><pre class="code-block">{{ JSON.stringify(selectedApi.public_response.schema, null, 2) }}</pre></TabPane>
          </Tabs>
          <p v-else>The success envelope has a null data value.</p>
          <template v-if="selectedApi.error_responses?.length"><h3>Error codes</h3><Table :columns="errorColumns" :data="selectedApi.error_responses" :scroll="{ x: 480 }" :bordered="false" :pagination="false" size="small" /></template>
        </article>
        <Empty v-else :description="search ? 'Try a different name, path, or group.' : 'Contact your platform administrator to grant access to APIs.'" />
      </div>
    </Card>
  </PageView>
</template>

<style scoped>
.catalog-layout { display: grid; grid-template-columns: 240px minmax(0, 1fr); gap: 24px; }
.catalog-sidebar { min-width: 0; border-right: 1px solid var(--color-border-2); padding-right: 16px; }
.catalog-sidebar :deep(.arco-menu) { margin-top: 12px; }
.catalog-menu-item { display: inline-flex; vertical-align: middle; gap: 8px; align-items: center; overflow: hidden; }
.catalog-document { min-width: 0; }
.document-heading, .document-actions, .endpoint { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
.document-heading { justify-content: space-between; }
.document-heading h2 { margin: 0; font-size: 20px; }
.document-heading p { color: var(--color-text-3); margin: 4px 0 0; }
.catalog-document h3 { margin: 24px 0 12px; font-size: 16px; }
.endpoint { margin: 16px 0; }
.request-schema { margin-top: 20px; }
.schema-note { color: var(--color-text-2); margin: 12px 0 8px; }
@media (max-width: 760px) { .catalog-layout { grid-template-columns: 1fr; } .catalog-sidebar { border-right: 0; border-bottom: 1px solid var(--color-border-2); padding: 0 0 16px; } }
</style>
