<script setup lang="ts">
import { Button, Input } from '@arco-design/web-vue'
import { computed, ref, nextTick, watch } from 'vue'
import { t } from '../../../shared/src/locale'
import type { APIRoute, Source, RequestSpec } from '../../../shared/src/api'
import MappingFlow from './MappingFlow.vue'
import SourceEditor from './SourceEditor.vue'
import Modal from '../../../shared/src/Modal.vue'
import { hasInvalidSourceInput, hasSourceContent } from './sourceDraft'
import { matchBindings, missingUpstreamTargets, requestPaths } from './editor'

const props = defineProps<{
  route: Pick<APIRoute, 'bindings' | 'public_request' | 'upstream_request'>
}>()
const bindingKeys = new WeakMap<object, number>()
let nextBindingKey = 0
const pendingRemoval = ref<number>()
function bindingKey(binding: object) {
  if (!bindingKeys.has(binding)) bindingKeys.set(binding, ++nextBindingKey)
  return bindingKeys.get(binding)!
}
function removeBinding(index: number, event: MouseEvent) {
  const binding = props.route.bindings[index]
  if (!binding) return
  const fieldset = (event.target as HTMLElement).closest('fieldset')
  if (binding.target.trim() || hasSourceContent(binding.source) || hasInvalidSourceInput(fieldset))
    pendingRemoval.value = index
  else props.route.bindings.splice(index, 1)
}
function confirmRemoval() {
  if (pendingRemoval.value === undefined) return
  props.route.bindings.splice(pendingRemoval.value, 1)
  pendingRemoval.value = undefined
}
const publicPaths = computed(() => requestPaths(props.route.public_request))
const upstreamPaths = computed(() => requestPaths(props.route.upstream_request))
const missingBindings = computed(() =>
  missingUpstreamTargets(
    props.route.upstream_request,
    new Set(props.route.bindings.map((binding) => binding.target)),
  ),
)

const selected = ref<number>()
watch(
  () => props.route.bindings.length,
  (count) => {
    if (!count) closeInspector()
  },
)
const active = computed(() =>
  props.route.bindings.find((row) => bindingKey(row) === selected.value),
)
const suggestions = computed(() => {
  const route = { ...props.route, bindings: [...props.route.bindings] }
  matchBindings(route)
  return route.bindings.slice(props.route.bindings.length)
})
const hasRows = computed(() => props.route.bindings.length > 0 || upstreamPaths.value.length > 0)
const unassigned = computed(() =>
  upstreamPaths.value.filter((field) => !props.route.bindings.some((row) => row.target === field)),
)
function closeInspector() {
  selected.value = undefined
}
function edit(binding: object) {
  selected.value = bindingKey(binding)
  nextTick(() =>
    document
      .getElementById('mapping-' + selected.value)
      ?.querySelector('input')
      ?.focus(),
  )
}
function locate(target: string) {
  const row = props.route.bindings.find((b) => b.target === target)
  if (row) edit(row)
}
defineExpose({ locate })
function add(target = '') {
  const list = props.route.bindings
  list.push({ target, source: { kind: 'public' } })
  edit(list[list.length - 1])
}
function sourceName(source: Source) {
  return {
    public: t('sourceEditor.publicRequestField'),
    fixed: t('sourceEditor.fixedJsonValue'),
    context: t('sourceEditor.requestContext'),
    credential: t('sourceEditor.upstreamIdentity'),
    concat: t('sourceEditor.concatenate'),
    expression: 'CEL',
  }[source.kind]
}
function summary(source: Source): string {
  switch (source.kind) {
    case 'fixed':
      return JSON.stringify(source.value) ?? ''
    case 'credential':
      return '[credential]'
    case 'expression':
      return source.expression?.code ?? ''
    case 'concat':
      return source.parts?.map((item) => summary(item) || '…').join(' + ') ?? ''
    default:
      return source.ref ?? ''
  }
}
function schema(spec: RequestSpec, field: string) {
  const [location, ...parts] = field.split('.')
  if (location === 'body') {
    let node = spec.body
    for (const part of parts) node = node?.properties?.[part]
    return node
  }
  if (location === 'query' || location === 'header' || location === 'path')
    return spec[location === 'header' ? 'headers' : location]?.[parts.join('.')]?.schema
}
function incomplete(source: Source): boolean {
  if (source.kind === 'concat') return !source.parts?.length || source.parts.some(incomplete)
  return !summary(source).trim()
}
const duplicateTargets = computed(() => {
  const seen = new Set<string>()
  const duplicates = new Set<string>()
  for (const { target } of props.route.bindings) {
    if (seen.has(target)) duplicates.add(target)
    seen.add(target)
  }
  return duplicates
})
function issue({ target, source }: APIRoute['bindings'][number]) {
  if (!target) return t('requestBindings.missingTarget')
  if (duplicateTargets.value.has(target)) return t('requestBindings.duplicateTarget')
  if (incomplete(source)) return t('requestBindings.missingSource')
  const from =
    source.kind === 'public' && source.ref
      ? schema(props.route.public_request, source.ref)?.type
      : undefined
  const to = schema(props.route.upstream_request, target)?.type
  if (!source.conversion && from && to && String(from) !== String(to))
    return t('requestBindings.checkTypes')
  return ''
}
const edges = computed(() =>
  props.route.bindings.map((binding) => ({
    id: bindingKey(binding),
    target: binding.target,
    source: binding.source,
    issue: issue(binding),
  })),
)
function selectEdge(id: number) {
  const binding = props.route.bindings.find((row) => bindingKey(row) === id)
  if (binding) edit(binding)
}
</script>

<template>
  <section
    id="api-bindings"
    class="editor-section"
  >
    <div class="toolbar">
      <h2>{{ t('requestBindings.parameterMapping') }}</h2>
      <span
        v-if="!hasRows"
        class="muted"
        >{{ t('requestBindings.noUpstreamFieldsYetAddParameters') }}</span
      >
      <Button
        size="small"
        v-if="suggestions.length"
        @click="route.bindings.push(...suggestions)"
        >{{ t('workspace.matchBindings') }} ({{ suggestions.length }})</Button
      >
      <Button
        size="small"
        @click="add()"
        >{{ t('routeForm.addBinding') }}</Button
      >
    </div>
    <div
      v-if="missingBindings.length"
      class="missing"
      role="status"
    >
      {{ t('routeForm.addBindingsForRequiredUpstreamFields') }}
      <template
        v-for="field in missingBindings"
        :key="field"
      >
        <Button
          v-if="upstreamPaths.includes(field)"
          size="mini"
          @click="add(field)"
          >＋ {{ field }}</Button
        >
        <code v-else>{{ field }}</code>
      </template>
    </div>
    <MappingFlow
      :edges="edges"
      :active="selected"
      @select="selectEdge"
    />
    <datalist id="api-upstream-fields">
      <option
        v-for="path in upstreamPaths"
        :key="path"
        :value="path"
      />
    </datalist>
    <datalist id="api-public-fields">
      <option
        v-for="path in publicPaths"
        :key="path"
        :value="path"
      />
    </datalist>

    <div
      v-if="hasRows"
      class="mapping-layout"
      :class="{ split: active }"
    >
      <div class="list">
        <table class="business-table">
          <thead>
            <tr>
              <th>{{ t('routeForm.upstreamTarget') }}</th>
              <th>{{ t('sourceEditor.source') }}</th>
              <th>{{ t('requestBindings.sourceValue') }}</th>
              <th>{{ t('common.status') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="binding in route.bindings"
              :key="bindingKey(binding)"
              :class="{ chosen: active === binding }"
              @click="edit(binding)"
            >
              <td>
                <button
                  type="button"
                  :title="binding.target"
                  @click.stop="edit(binding)"
                >
                  {{ binding.target || t('requestBindings.setTarget') }}
                </button>
              </td>
              <td>{{ sourceName(binding.source) }}</td>
              <td :title="summary(binding.source)">
                <code>{{ summary(binding.source) || '-' }}</code>
              </td>
              <td :class="{ warning: issue(binding) }">
                {{ issue(binding) || t('requestBindings.mapped') }}
              </td>
            </tr>
            <tr
              v-for="field in unassigned"
              :key="field"
            >
              <td>
                <code :title="field">{{ field }}</code>
              </td>
              <td colspan="2">
                <Button
                  size="mini"
                  type="text"
                  @click="add(field)"
                  >{{ t('routeForm.bind') }} {{ field }}</Button
                >
              </td>
              <td :class="{ warning: missingBindings.includes(field) }">
                {{
                  missingBindings.includes(field)
                    ? t('requestBindings.missingSource')
                    : t('requestBindings.optional')
                }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <aside v-show="active">
        <div class="toolbar">
          <h3>{{ t('requestBindings.mappingSettings') }}</h3>
          <Button
            size="mini"
            :aria-label="t('common.close')"
            @click="closeInspector"
            >×</Button
          >
        </div>
        <fieldset
          v-for="(binding, index) in route.bindings"
          :key="bindingKey(binding)"
          :id="'mapping-' + bindingKey(binding)"
          v-show="active === binding"
          class="editor-section"
          @reveal-field="edit(binding)"
        >
          <label
            >{{ t('routeForm.upstreamTarget')
            }}<Input
              v-model.trim="binding.target"
              :input-attrs="{
                list: 'api-upstream-fields',
                'aria-label': t('routeForm.bindingTarget'),
                required: true,
              }"
              placeholder="body.field"
          /></label>
          <SourceEditor
            :source="binding.source"
            field-list="api-public-fields"
          />
          <Button
            type="text"
            status="danger"
            @click="removeBinding(index, $event)"
            >{{ t('routeForm.removeBinding') }}</Button
          >
        </fieldset>
      </aside>
    </div>
    <Modal
      v-if="pendingRemoval !== undefined"
      :title="t('sourceChange.bindingTitle')"
      :submit="t('sourceChange.bindingConfirm')"
      :busy="false"
      @close="pendingRemoval = undefined"
      @submit="confirmRemoval"
    >
      <p>{{ t('sourceChange.bindingLoss') }}</p>
      <code v-if="route.bindings[pendingRemoval]?.target">{{
        route.bindings[pendingRemoval].target
      }}</code>
    </Modal>
  </section>
</template>

<style scoped>
.editor-section {
  display: grid;
  gap: 12px;
  scroll-margin-top: 64px;
}
.editor-section > .arco-btn {
  justify-self: start;
}

#api-bindings {
  border-top: 1px solid var(--color-border-2);
  padding-top: 16px;
  container-type: inline-size;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
}
.toolbar,
.missing {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
.toolbar :is(h2, h3) {
  margin: 0 auto 0 0;
}
.toolbar:has(.muted) h2 {
  margin-right: 4px;
}
.toolbar .muted {
  margin-right: auto;
  font-size: 13px;
}
.mapping-layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
  align-items: start;
}
.split {
  grid-template-columns: minmax(0, 1fr) minmax(360px, 32%);
}
.list {
  overflow: auto;
}
table {
  table-layout: fixed;
  width: 100%;
  min-width: 550px;
  border-collapse: collapse;
}
th,
td {
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  padding: 0 10px;
  height: 44px;
  border-bottom: 1px solid var(--color-border-2);
}
th,
tr:nth-child(even) {
  background: var(--color-fill-1);
}
th:first-child {
  width: 30%;
}
th:last-child {
  width: 23%;
}
td button {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
}
td > button:not(.arco-btn) {
  font: inherit;
  color: rgb(var(--primary-6));
  cursor: pointer;
  background: none;
  border: none;
  padding: 0;
}
tr:has(td button:not(.arco-btn)) {
  cursor: pointer;
}
tbody tr:hover,
tbody tr.chosen {
  background: var(--color-primary-light-1);
}
.warning,
.missing {
  color: rgb(var(--orange-7));
}
aside {
  position: sticky;
  top: 64px;
  border: 1px solid var(--color-border-2);
  padding: 16px;
  border-radius: var(--border-radius-small);
  overflow-wrap: anywhere;
}
aside > fieldset {
  border: 0;
  margin: 12px 0 0;
  padding: 0;
  min-width: 0;
}
aside :deep(.form-grid) {
  grid-template-columns: minmax(0, 1fr);
}
aside :deep(fieldset) {
  min-width: 0;
}
@container (max-width:940px) {
  .split {
    grid-template-columns: minmax(0, 1fr);
  }

  aside {
    position: static;
    grid-row: 1;
  }
}
.editor-section :deep(.named-row) {
  display: flex;
  align-items: end;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
