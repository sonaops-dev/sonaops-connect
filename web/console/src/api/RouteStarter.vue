<script setup lang="ts">
import { ref, computed } from 'vue'
import { Button, Input, Select } from '@arco-design/web-vue'
import { IconApps, IconArrowRight } from '@arco-design/web-vue/es/icon'
import { locale, t } from '../../../shared/src/locale'
import type { APIRoute } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import { buildRoute, scenarios, type Scenario } from './routeTemplates'
const props = defineProps<{
  disabled: boolean
  existing: APIRoute[]
  groups: { id: string; name: string }[]
  upstreams: {
    id: string
    name: string
    enabled: boolean
    published_config?: { revision?: string } | null
  }[]
}>()
const emit = defineEmits<{ create: [route: APIRoute] }>()
const zh = computed(() => locale.value === 'zh-CN')
const title = computed(() => (zh.value ? '从模板创建' : 'Use template'))
const visible = ref(false)
const scenario = ref<Scenario>('detail')
const resource = ref('')
const group = ref('')
const upstream = ref('')
const services = computed(() =>
  props.upstreams.filter((u) => u.enabled && u.published_config?.revision),
)
const draft = computed(() => buildRoute(scenario.value, resource.value || 'orders'))
const conflict = computed(
  () =>
    resource.value &&
    props.existing.some(
      (api) =>
        api.key === draft.value.key ||
        (api.method === draft.value.method && api.path === draft.value.path),
    ),
)
function start() {
  group.value = props.groups.length === 1 ? props.groups[0].id : ''
  upstream.value = services.value.length === 1 ? services.value[0].id : ''
  visible.value = true
}
function create() {
  const service = services.value.find((s) => s.id === upstream.value)
  if (!service || !props.groups.some((g) => g.id === group.value) || !valid.value) return
  const route = buildRoute(scenario.value, resource.value)
  route.name =
    resource.value + ' · ' + scenarios.find((x) => x[0] === scenario.value)![zh.value ? 2 : 3]
  route.upstream_id = service.id
  route.group_id = group.value
  emit('create', route)
  visible.value = false
  resource.value = ''
}
const valid = computed(
  () =>
    /^[a-z][a-z0-9-]{0,49}$/.test(resource.value) &&
    services.value.some((s) => s.id === upstream.value) &&
    props.groups.some((g) => g.id === group.value),
)
</script>
<template>
  <Button
    :disabled="disabled"
    @click="start"
    ><template #icon><IconApps /></template>{{ title }}</Button
  >
  <Modal
    v-if="visible"
    wide
    :busy="false"
    :title="title"
    :submit="zh ? '进入编辑器' : 'Open editor'"
    :submit-disabled="disabled || !valid"
    @close="visible = false"
    @submit="create"
  >
    <div class="scenario-select">
      <Select
        v-model="scenario"
        :aria-label="title"
        :options="
          scenarios.map(([value, method, name, en]) => ({
            value,
            label: method + ' · ' + (zh ? name : en),
          }))
        "
      />
    </div>
    <div class="scenarios">
      <Button
        v-for="[id, method, name, en] in scenarios"
        :key="id"
        :aria-pressed="scenario === id"
        @click="scenario = id"
        ><HttpMethod :method="method" />{{ zh ? name : en }}</Button
      >
    </div>
    <div class="starter-fields">
      <label
        >{{ zh ? '资源名（小写英文、数字或短横线）' : 'Resource (lowercase slug)'
        }}<Input
          v-model.trim="resource"
          :max-length="50"
          placeholder="orders"
          :input-attrs="{ required: true }"
      /></label>
      <div class="control-field">
        {{ t('routeForm.apiGroup')
        }}<Select
          :aria-label="t('routeForm.apiGroup')"
          v-model="group"
          allow-search
          :placeholder="t('routeForm.selectGroup')"
          :options="groups.map((g) => ({ value: g.id, label: g.name }))"
        />
      </div>
      <div class="control-field">
        {{ t('routeForm.upstream')
        }}<Select
          :aria-label="t('routeForm.upstream')"
          v-model="upstream"
          allow-search
          :placeholder="t('routeForm.selectUpstream')"
          :options="services.map((s) => ({ value: s.id, label: s.name }))"
        />
      </div>
    </div>
    <p
      v-if="!groups.length || !services.length"
      role="status"
    >
      {{
        zh
          ? '需要可用的 API 分组和已发布的上游服务。'
          : 'A group and a published upstream are required.'
      }}
    </p>
    <p
      v-if="resource && !/^[a-z][a-z0-9-]*$/.test(resource)"
      role="alert"
    >
      {{
        zh
          ? '请以小写字母开头，只使用小写字母、数字和短横线。'
          : 'Start with a lowercase letter. Use lowercase letters, digits and hyphens.'
      }}
    </p>
    <p
      role="status"
      v-if="conflict"
    >
      {{
        zh
          ? '此标识或路由已存在，请在保存前修改。'
          : 'This key or route already exists. Change it before saving.'
      }}
    </p>
    <div class="preview">
      <strong>{{
        resource ? (zh ? '路由预览' : 'Route preview') : zh ? '示例' : 'Example'
      }}</strong>
      <code>{{ draft.method }} {{ draft.path }}</code
      ><IconArrowRight /><code>{{ draft.upstream_path }}</code>
      <span v-if="draft.bindings.length"
        >{{ zh ? '自动映射' : 'Mapped' }} ·
        {{ draft.bindings.map((b) => b.target).join(', ') }}</span
      >
    </div>
    <span class="muted">{{
      zh
        ? '进入编辑器后可修改路径和参数。请核对上游协议并选择允许公开的字段。'
        : 'Review paths, parameters and upstream behavior, then select the fields to expose.'
    }}</span>
  </Modal>
</template>
<style scoped>
.scenarios,
.starter-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(205px, 100%), 1fr));
  gap: 10px;
}
.scenarios button {
  display: flex;
  gap: 10px;
  justify-content: start;
  height: 40px;
}
.scenarios button[aria-pressed='true'] {
  background: var(--color-primary-light-1);
  color: rgb(var(--primary-6));
  border-color: rgb(var(--primary-6));
}
.starter-fields label {
  display: grid;
  align-content: end;
  gap: 6px;
  min-width: 0;
}
.preview {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  background: var(--color-fill-1);
  padding: 12px;
  overflow-wrap: anywhere;
}
@media (max-width: 560px) {
  .scenarios {
    display: none;
  }
}
@media (min-width: 561px) {
  .scenario-select {
    display: none;
  }
}
</style>
