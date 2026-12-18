<script setup lang="ts">
import { Button, Input } from '@arco-design/web-vue'
import { computed, ref, nextTick, watch } from 'vue'
import { t, locale } from '../../../shared/src/locale'
import type { APIRoute, Source, RequestSpec } from '../../../shared/src/api'
import SourceEditor from './SourceEditor.vue'
import Modal from '../../../shared/src/Modal.vue'
import { hasInvalidSourceInput, hasSourceContent } from './sourceDraft'
import { matchBindings, missingUpstreamTargets, requestPaths } from './editor'

const props = defineProps<{ route: APIRoute }>()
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

const tr = (zh: string, en: string) => (locale.value === 'zh-CN' ? zh : en)
const selected = ref<number>()
const preview = ref(false)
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
  preview.value = false
  selected.value = undefined
}
function edit(binding: object) {
  selected.value = bindingKey(binding)
  preview.value = false
  nextTick(() =>
    document
      .getElementById('mapping-' + selected.value)
      ?.querySelector('input')
      ?.focus(),
  )
}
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
  if (!target) return tr('缺少目标', 'Missing target')
  if (duplicateTargets.value.has(target)) return tr('目标重复', 'Duplicate target')
  if (incomplete(source)) return tr('缺少来源', 'Missing source')
  const from =
    source.kind === 'public' && source.ref
      ? schema(props.route.public_request, source.ref)?.type
      : undefined
  const to = schema(props.route.upstream_request, target)?.type
  if (!source.conversion && from && to && String(from) !== String(to))
    return tr('检查类型', 'Check types')
  return ''
}
const sample = computed(() => {
  const result: Record<string, unknown> = Object.create(null)
  const branches = new Set<unknown>()
  for (const { target, source } of props.route.bindings) {
    if (!target) continue
    const [location, ...parts] = target.split('.')
    const fields = location === 'body' ? [location, ...parts] : [location, parts.join('.')]
    let parent = result
    for (const field of fields.slice(0, -1)) {
      if (!Object.hasOwn(parent, field)) {
        parent[field] = Object.create(null)
        branches.add(parent[field])
      }
      if (!branches.has(parent[field])) return tr('目标字段冲突', 'Conflicting target fields')
      parent = parent[field] as Record<string, unknown>
    }
    const key = fields[fields.length - 1]
    if (Object.hasOwn(parent, key)) return tr('目标字段冲突', 'Conflicting target fields')
    const model =
      source.kind === 'public' && source.ref
        ? schema(props.route.public_request, source.ref)
        : undefined
    parent[key] = source.conversion
      ? '[' + source.conversion.kind + ']'
      : source.kind === 'fixed'
        ? source.value === undefined
          ? '…'
          : source.value
        : (model?.default ?? model?.enum?.[0] ?? '[' + (summary(source) || '…') + ']')
  }
  return JSON.stringify(result, null, 2)
})
</script>

<template>
  <section
    id="api-bindings"
    class="editor-section"
  >
    <div class="toolbar">
      <h2>{{ tr('参数映射', 'Parameter mapping') }}</h2>
      <span
        v-if="!hasRows"
        class="muted"
        >{{
          tr('暂无上游字段，可在上方添加参数。', 'No upstream fields yet. Add parameters above.')
        }}</span
      >
      <Button
        size="small"
        v-if="suggestions.length"
        @click="route.bindings.push(...suggestions)"
        >{{ t('workspace.matchBindings') }} ({{ suggestions.length }})</Button
      >
      <Button
        size="small"
        v-if="route.bindings.length"
        @click="preview = !preview"
        :aria-pressed="preview"
        >{{ tr('预览请求', 'Preview request') }}</Button
      >
      <Button
        size="small"
        type="primary"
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
      :class="{ split: preview || active }"
    >
      <div class="list">
        <table>
          <thead>
            <tr>
              <th>{{ t('routeForm.upstreamTarget') }}</th>
              <th>{{ t('sourceEditor.source') }}</th>
              <th>{{ tr('来源值', 'Source value') }}</th>
              <th>{{ tr('状态', 'Status') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="binding in route.bindings"
              :key="bindingKey(binding)"
              :class="{ chosen: active === binding && !preview }"
              @click="edit(binding)"
            >
              <td>
                <button
                  type="button"
                  :title="binding.target"
                  @click.stop="edit(binding)"
                >
                  {{ binding.target || tr('设置目标', 'Set target') }}
                </button>
              </td>
              <td>{{ sourceName(binding.source) }}</td>
              <td :title="summary(binding.source)">
                <code>{{ summary(binding.source) || '—' }}</code>
              </td>
              <td :class="{ warning: issue(binding) }">
                {{ issue(binding) || tr('已映射', 'Mapped') }}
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
                    ? tr('缺少来源', 'Missing source')
                    : tr('可选', 'Optional')
                }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <aside v-show="preview || active">
        <div class="toolbar">
          <strong>{{
            preview ? tr('请求示意', 'Request outline') : tr('映射设置', 'Mapping settings')
          }}</strong>
          <Button
            size="mini"
            :aria-label="tr('关闭', 'Close')"
            @click="closeInspector"
            >×</Button
          >
        </div>
        <template v-if="preview">
          <p class="muted">
            {{
              tr(
                '仅预览映射字段。动态值以占位符表示，不执行表达式或调用上游。',
                'Mapped fields only. Dynamic values use placeholders. No expressions run or requests are sent.',
              )
            }}
          </p>
          <code>{{ route.upstream_method }} {{ route.upstream_path }}</code>
          <pre>{{ sample }}</pre>
        </template>
        <fieldset
          v-for="(binding, index) in route.bindings"
          :key="bindingKey(binding)"
          :id="'mapping-' + bindingKey(binding)"
          v-show="!preview && active === binding"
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
.toolbar :is(h2, strong) {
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
th {
  color: var(--color-text-2);
  font-weight: 500;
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
  top: 12px;
  max-height: 60vh;
  overflow: auto;
  border: 1px solid var(--color-border-2);
  padding: 16px;
  border-radius: 6px;
  overflow-wrap: anywhere;
}
aside pre {
  white-space: pre-wrap;
  background: var(--color-fill-1);
  padding: 12px;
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
  .split .list {
    max-height: 38vh;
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
