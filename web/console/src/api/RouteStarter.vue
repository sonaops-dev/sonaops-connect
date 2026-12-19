<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { Button, Input, Select } from '@arco-design/web-vue'
import { IconApps, IconArrowRight } from '@arco-design/web-vue/es/icon'
import { t } from '../../../shared/src/locale'
import type { APIRoute } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import { buildRoute, scenarios, type Scenario } from './routeTemplates'
import type { Group, ServiceChoice } from '../consoleAPI'
import { productLabel, servicesForGroup } from '../products'
const props = defineProps<{
  disabled: boolean
  existing: APIRoute[]
  groups: Group[]
  services: ServiceChoice[]
}>()
const emit = defineEmits<{ create: [route: APIRoute] }>()
const title = computed(() => t('routeTemplate.useTemplate'))
const visible = ref(false)
const scenario = ref<Scenario>('detail')
const resource = ref('')
const group = ref('')
const service = ref('')
const services = computed(() =>
  servicesForGroup(props.groups, group.value, props.services).filter(
    (service) => service.enabled && service.published_config?.revision,
  ),
)
watch(group, () => {
  if (!services.value.some((entry) => entry.id === service.value)) service.value = ''
})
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
  service.value = services.value.length === 1 ? services.value[0].id : ''
  visible.value = true
}
function create() {
  const target = services.value.find((s) => s.id === service.value)
  if (!target || !props.groups.some((g) => g.id === group.value) || !valid.value) return
  const route = buildRoute(scenario.value, resource.value)
  route.name = t('routeTemplate.defaultName', {
    resource: resource.value,
    scenario: t(scenarios.find(([id]) => id === scenario.value)![2]),
  })
  route.service_id = target.id
  route.group_id = group.value
  emit('create', route)
  visible.value = false
  resource.value = ''
}
const valid = computed(
  () =>
    /^[a-z][a-z0-9-]{0,49}$/.test(resource.value) &&
    services.value.some((s) => s.id === service.value) &&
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
    :submit="t('routeTemplate.openEditor')"
    :submit-disabled="disabled || !valid"
    @close="visible = false"
    @submit="create"
  >
    <div class="scenario-select">
      <Select
        v-model="scenario"
        :aria-label="title"
        :options="
          scenarios.map(([value, method, labelKey]) => ({
            value,
            label: method + ' · ' + t(labelKey),
          }))
        "
      />
    </div>
    <div class="scenarios">
      <Button
        v-for="[id, method, labelKey] in scenarios"
        :key="id"
        :aria-pressed="scenario === id"
        @click="scenario = id"
        ><HttpMethod :method="method" />{{ t(labelKey) }}</Button
      >
    </div>
    <div class="starter-fields">
      <label
        >{{ t('routeTemplate.resourceLowercaseSlug')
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
          :options="groups.map((g) => ({ value: g.id, label: productLabel(g) }))"
        />
      </div>
      <div class="control-field">
        {{ t('routeForm.service')
        }}<Select
          :aria-label="t('routeForm.service')"
          v-model="service"
          allow-search
          :placeholder="t('routeForm.selectService')"
          :options="services.map((s) => ({ value: s.id, label: s.name }))"
        />
      </div>
    </div>
    <p
      v-if="!groups.length || !services.length"
      role="status"
    >
      {{ t('routeTemplate.prerequisites') }}
    </p>
    <p
      v-if="resource && !/^[a-z][a-z0-9-]*$/.test(resource)"
      role="alert"
    >
      {{ t('routeTemplate.resourceFormatHint') }}
    </p>
    <p
      role="status"
      v-if="conflict"
    >
      {{ t('routeTemplate.routeConflict') }}
    </p>
    <div class="preview">
      <span>{{ resource ? t('routeTemplate.routePreview') : t('routeTemplate.example') }}</span>
      <code>{{ draft.method }} {{ draft.path }}</code
      ><IconArrowRight /><code>{{ draft.service_path }}</code>
      <span v-if="draft.bindings.length"
        >{{ t('routeTemplate.mapped') }} ·
        {{ draft.bindings.map((b) => b.target).join(', ') }}</span
      >
    </div>
    <span class="muted">{{ t('routeTemplate.reviewHint') }}</span>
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
