<script setup lang="ts">
import { ref, onBeforeUnmount } from 'vue'
import { Alert, Button, Select } from '@arco-design/web-vue'
import { t, type MessageKey } from '../../shared/src/locale'
import { timestamp, message, uiMessage } from '../../shared/src/api'
import { admin } from './consoleAPI'
import StatusText from '../../shared/src/StatusText.vue'

const props = defineProps<{ application: string }>()
const checks = [
  'developer_enabled',
  'application_enabled',
  'developer_granted',
  'application_assigned',
  'published',
  'api_enabled',
  'not_retired',
  'within_sunset',
  'upstream_enabled',
] as const
type Diagnostic = Partial<Record<(typeof checks)[number], boolean>> & {
  base_version: number
  configuration_allowed: boolean
  version?: string
  state?: 'active' | 'deprecated' | 'retired'
  sunset_at?: string
}
const options = ref<{ label: string; value: string }[]>()
const api = ref<string>()
const busy = ref(false)
const result = ref<Diagnostic>()
const failure = ref('')
let sequence = 0
onBeforeUnmount(() => sequence++)
async function load() {
  const current = ++sequence
  busy.value = true
  failure.value = ''
  result.value = undefined
  try {
    if (!options.value) {
      const routes = await admin.list<{ id: string; name: string; key: string }>('apis')
      if (current === sequence)
        options.value = routes.map((route) => ({
          value: route.id,
          label: route.name + ' · ' + route.key,
        }))
    } else if (api.value) {
      const report = await admin.get<Diagnostic>(
        `applications/${props.application}/access/${api.value}`,
      )
      if (current === sequence) result.value = report
    }
  } catch (error) {
    if (current === sequence) failure.value = uiMessage(message(error))
  } finally {
    if (current === sequence) busy.value = false
  }
}
</script>
<template>
  <section class="access-check">
    <Button
      v-if="!options"
      :loading="busy"
      @click="load"
      >{{ t('accessCheck.title') }}</Button
    >
    <template v-else>
      <h3>{{ t('accessCheck.title') }}</h3>
      <div class="action-row">
        <Select
          style="flex: 1; min-width: 180px"
          v-model="api"
          allow-search
          :options="options"
          :aria-label="t('accessCheck.select')"
          :placeholder="t('accessCheck.select')"
          :disabled="busy"
          @change="load"
        />
        <Button
          :disabled="!api"
          :loading="busy"
          @click="load"
          >{{ t('pageView.refresh') }}</Button
        >
      </div>
      <p class="muted">{{ t('accessCheck.scope') }}</p>
      <template v-if="result">
        <Alert :type="result.configuration_allowed ? 'success' : 'warning'">{{
          t(result.configuration_allowed ? 'accessCheck.allow' : 'accessCheck.block')
        }}</Alert>
        <p>
          {{ t('migration.release', { base: result.base_version }) }}
          <template v-if="result.version">
            · {{ result.version }}
            <template v-if="result.state">
              · {{ t(`accessCheck.${result.state}`) }}</template
            ></template
          ><template v-if="result.sunset_at">
            · {{ t('accessCheck.deadline', { at: timestamp(result.sunset_at) }) }}</template
          >
        </p>
        <template
          v-for="item in checks"
          :key="item"
        >
          <StatusText
            v-if="result[item] !== undefined"
            :status="result[item] ? 'success' : 'danger'"
            :text="
              t(`accessCheck.${item}` as MessageKey) +
              ' · ' +
              t(result[item] ? 'accessCheck.yes' : 'accessCheck.no')
            "
          />
        </template>
      </template>
    </template>
    <Alert
      v-if="failure"
      type="error"
      >{{ failure }}</Alert
    >
  </section>
</template>
<style scoped>
.access-check {
  display: grid;
  gap: 8px;
  margin-block: 12px;
  justify-items: start;
  overflow-wrap: anywhere;
}
.access-check p,
.access-check h3 {
  margin: 0;
}
.access-check .action-row {
  width: 100%;
}
</style>
