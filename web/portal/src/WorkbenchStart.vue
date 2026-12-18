<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, Select, Step, Steps } from '@arco-design/web-vue'
import { locale, t } from '../../shared/src/locale'
import CatalogCallExample from './CatalogCallExample.vue'
import type { PublishedAPI, WorkbenchApplication } from './workbench'

const props = defineProps<{
  applications: WorkbenchApplication[]
  catalog: PublishedAPI[]
  supportEmail: string
  connected: boolean
  ready: boolean
}>()
const emit = defineEmits<{
  navigate: [name: string, params?: URLSearchParams]
}>()
const zh = computed(() => locale.value === 'zh-CN')
const enabled = computed(() =>
  props.applications
    .filter((app) => app.enabled)
    .sort((a, b) => Number(b.has_credentials) - Number(a.has_credentials)),
)
const scoped = computed(() => {
  const ids = new Set(enabled.value.flatMap((app) => app.api_ids))
  return props.catalog.filter((api) => ids.has(api.id))
})
const state = computed(() => {
  if (!props.catalog.length) return 'unavailable'
  if (!props.applications.length) return 'create'
  if (!enabled.value.length) return 'disabled'
  if (!scoped.value.length) return 'scope'
  return 'request'
})
const blocked = computed(() => state.value === 'unavailable' || state.value === 'disabled')
const help = computed(() => {
  if (state.value === 'unavailable')
    return zh.value ? '当前账号没有可用 API' : 'No APIs available for this account'
  if (state.value === 'disabled') return zh.value ? '应用已停用' : 'Applications disabled'
  if (state.value === 'scope')
    return zh.value ? '为应用选择 API' : 'Choose APIs for your application'
  if (state.value === 'request' && !app.value?.has_credentials)
    return zh.value ? '为应用创建凭证' : 'Create application credentials'
  return props.connected ? t('portal.gettingStarted') : t('portal.onboardingTitle')
})
const choices = computed(() => (state.value === 'create' ? props.catalog : scoped.value))
const selection = ref('')
const example = computed(() => {
  const selected = choices.value.find((api) => api.id === selection.value)
  if (selected) return selected
  const ready = new Set(
    enabled.value.filter((item) => item.has_credentials).flatMap((item) => item.api_ids),
  )
  return choices.value.find((api) => ready.has(api.id)) ?? choices.value[0]
})
const app = computed(() =>
  enabled.value.find((item) => example.value && item.api_ids.includes(example.value.id)),
)
function go(page: 'debug' | 'catalog') {
  const api = example.value
  if (!api || (page === 'debug' && (!props.ready || api.websocket_policy || !app.value))) return
  const query = new URLSearchParams({ api: api.id })
  if (app.value) query.set('application_id', app.value.id)
  emit('navigate', page, query)
}
function configure(tab: 'scope' | 'credentials') {
  const target = tab === 'scope' ? enabled.value[0] : app.value
  if (target)
    emit('navigate', 'applications', new URLSearchParams({ application_id: target.id, tab }))
}
</script>

<template>
  <section
    class="start"
    :class="{ guide: !connected && example }"
  >
    <div
      v-if="!connected || !example || !app?.has_credentials"
      class="guidance"
    >
      <h2>{{ help }}</h2>
      <template v-if="blocked">
        <p>
          {{
            state === 'disabled'
              ? zh
                ? '请联系平台管理员恢复应用后再调试。'
                : 'Ask your platform administrator to enable an application before debugging.'
              : zh
                ? '请联系平台管理员确认 API 已发布，并为你的开发者账号授权。'
                : 'Ask your platform administrator to publish an API and grant access to your developer account.'
          }}
        </p>
        <a
          v-if="supportEmail"
          :href="'mailto:' + supportEmail"
          >{{ supportEmail }}</a
        >
      </template>
      <template v-else>
        <Steps
          v-if="!connected"
          direction="vertical"
          size="small"
          :current="state === 'create' ? 1 : state === 'scope' ? 2 : app?.has_credentials ? 4 : 3"
        >
          <Step :title="t('applications.createApplication')" />
          <Step :title="zh ? '选择应用可调用的 API' : 'Choose allowed APIs'" />
          <Step :title="zh ? '生成应用凭证' : 'Create application credentials'" />
          <Step
            :title="zh ? '获取短期令牌，发送首次请求' : 'Get a token and send your first request'"
            :description="
              zh
                ? '用应用凭证换取访问令牌，只在调试器中填写短期令牌。'
                : 'Exchange application credentials for a short-lived access token. Only enter that token in the debugger.'
            "
          />
        </Steps>
        <div class="action-row">
          <Button
            v-if="state === 'create'"
            type="primary"
            :disabled="!ready"
            @click="emit('navigate', 'create-application')"
            >{{ t('applications.createApplication') }}</Button
          >
          <Button
            v-else-if="state === 'scope'"
            type="primary"
            :disabled="!ready"
            @click="configure('scope')"
            >{{ t('portalCreate.editScope') }}</Button
          >
          <Button
            v-else
            :type="app?.has_credentials ? 'secondary' : 'primary'"
            :disabled="!ready"
            @click="configure('credentials')"
            >{{ t('credentialsDialog.applicationCredentials') }}</Button
          >
          <Button
            type="text"
            @click="emit('navigate', 'help')"
            >{{ zh ? '获取令牌指南' : 'Token guide' }}</Button
          >
        </div>
      </template>
    </div>
    <div
      v-if="example"
      class="sample"
    >
      <div class="sample-title">
        <h2>{{ connected ? t('portal.gettingStarted') : zh ? '请求示例' : 'Example request' }}</h2>
        <Button
          type="text"
          @click="go('catalog')"
          >{{ t('portal.apiDocumentation') }}</Button
        >
      </div>
      <Select
        v-if="choices.length > 1"
        :model-value="example.id"
        allow-search
        aria-label="API"
        :options="
          choices.map((api) => ({
            value: api.id,
            label: api.name + ' · ' + api.method + ' ' + api.path,
          }))
        "
        @change="selection = String($event)"
      />
      <span v-else>{{ example.name }}</span>
      <CatalogCallExample
        :api="example"
        :compact="connected"
      />
      <Alert
        v-if="!['GET', 'HEAD'].includes(example.method)"
        type="warning"
      >
        {{
          zh
            ? '此操作可能修改真实数据。发送前请核对参数和目标环境。'
            : 'This operation may change live data. Verify inputs and environment before sending.'
        }}
      </Alert>
      <div
        v-if="app"
        class="action-row"
      >
        <Button
          v-if="!example.websocket_policy && app.has_credentials"
          :type="connected ? 'secondary' : 'primary'"
          :disabled="!ready"
          @click="go('debug')"
          >{{ t('catalog.openDebugger') }}</Button
        >
        <span class="context">{{ t('common.application') }} · {{ app.name }}</span>
      </div>
    </div>
  </section>
</template>

<style scoped>
.start {
  display: grid;
  gap: 24px;
  align-content: start;
  min-width: 0;
  background: var(--color-bg-2);
  border-radius: var(--overview-radius);
  padding: 20px;
  overflow-wrap: anywhere;
}
.guidance,
.sample {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
  gap: 12px;
  min-width: 0;
}
.guidance {
  gap: 16px;
}
.sample-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
h2 {
  font-size: 16px;
  line-height: 24px;
  font-weight: 500;
  margin: 0;
}
p,
.context {
  color: var(--color-text-2);
  line-height: 22px;
  margin: 0;
}
@container overview (min-width: 840px) {
  .guide {
    grid-template-columns: minmax(280px, 2fr) minmax(0, 3fr);
  }
}
@container overview (max-width: 480px) {
  .start {
    padding: 16px;
  }
}
</style>
