<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, Checkbox, Select } from '@arco-design/web-vue'
import CopyButton from '../../shared/src/CopyButton.vue'
import { t } from '../../shared/src/locale'
import type { PublicAPI } from '../../shared/src/api'
import { publicRequest } from './publicRequest'
const props = defineProps<{ api: PublicAPI; compact?: boolean }>()
const languages = {
  http: 'HTTP',
  curl: 'cURL',
  python: 'Python',
  node: 'Node.js',
  go: 'Go',
  java: 'Java',
  csharp: 'C#',
}
const mode = ref<keyof typeof languages>(props.api.websocket_policy ? 'python' : 'http')
const clients = computed(() => ({
  node: props.api.websocket_policy ? 'ws' : 'Node.js 22+',
  python: props.api.websocket_policy ? 'websocket-client' : 'requests',
  go: props.api.websocket_policy ? 'Go + github.com/coder/websocket' : 'Go',
  java: 'Java 21+',
  csharp: '.NET 10',
  curl: 'cURL',
  http: 'HTTP',
}))
const modes = computed(() =>
  Object.entries(languages)
    .filter(([key]) => !props.api.websocket_policy || !['http', 'curl'].includes(key))
    .map(([value, label]) => ({ value, label })),
)
const example = computed(() => publicRequest(props.api))
const source = computed(() =>
  mode.value === 'curl'
    ? example.value.command
    : example.value[mode.value] || example.value.command,
)
const wrap = ref(true)
const expanded = ref(false)
watch(
  () => props.api.id,
  () => {
    if (!modes.value.some((item) => item.value === mode.value)) mode.value = 'python'
  },
)
watch(source, () => {
  expanded.value = false
})
const lines = computed(() => source.value.trimEnd().split(/\r?\n/))
const canExpand = computed(() => props.compact && lines.value.length > 3)
const preview = computed(() =>
  canExpand.value && !expanded.value
    ? lines.value.slice(0, 3).join('\n') + ' …'
    : source.value.trimEnd(),
)
const parts = computed(() => preview.value.split(/(\$[A-Z_]+|--[\w-]+|\bcurl\b)/g))
</script>
<template>
  <div class="call-example">
    <div class="example-actions">
      <Select
        v-model="mode"
        :options="modes"
        style="width: 128px"
        :aria-label="t('catalog.callExample')"
      />
      <Button
        v-if="canExpand"
        type="text"
        size="small"
        :aria-expanded="expanded"
        @click="expanded = !expanded"
      >
        {{ t(expanded ? 'catalog.collapseExample' : 'catalog.showFullExample') }}
      </Button>
      <Checkbox
        v-if="!compact || expanded"
        v-model="wrap"
        >{{ t('catalog.wrap') }}</Checkbox
      ><CopyButton
        :value="source"
        :name="t('catalog.callExample')"
      />
    </div>
    <pre
      :class="{ wrap: wrap || (compact && !expanded), preview: compact && !expanded }"
      tabindex="0"
    ><code><span v-for="(part,index) in parts" :key="index" :class="{syntax:index%2, variable:index%2 && part.startsWith('$')}">{{part}}</span></code></pre>
    <p v-if="mode !== 'http' && (!canExpand || expanded)">
      {{
        t('help.clientExampleHint', {
          origin: api.websocket_policy ? 'WEBSOCKET_ORIGIN' : 'API_ORIGIN',
          client: clients[mode],
        })
      }}
    </p>
    <p v-else-if="!canExpand || expanded">
      {{
        t(
          api.websocket_policy
            ? 'workbench.socketHelp'
            : mode === 'http'
              ? 'workbench.httpHelp'
              : 'catalog.callExampleHelp',
        )
      }}
    </p>
    <p v-if="api.task && (!canExpand || expanded)">
      {{ t('help.taskClient', { role: api.task.role, retry: api.task.retry_after_seconds }) }}
    </p>
    <p v-if="api.stream_policy && (!canExpand || expanded)">
      {{
        t('help.streamClient', {
          terminal:
            api.stream_policy.completion_event ||
            api.stream_policy.terminal_field ||
            api.stream_policy.completion ||
            api.stream_policy.kind,
        })
      }}
    </p>
  </div>
</template>
<style scoped>
.example-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  padding: 4px 8px 4px 16px;
  border-bottom: 1px solid var(--color-border-2);
}
.example-actions,
pre {
  background: var(--color-fill-1);
}
.example-actions > :first-child {
  margin-right: auto;
}
pre {
  margin: 0;
  overflow: auto;
  white-space: pre;
  padding: 16px;
  font-size: 13px;
  line-height: 22px;
}
.preview {
  padding: 10px 12px;
}
.wrap {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.syntax {
  color: rgb(var(--primary-7));
}
.variable {
  color: rgb(var(--green-7));
}
p {
  margin: 12px 0 0;
  overflow-wrap: anywhere;
  color: var(--color-text-2);
  line-height: 22px;
}
</style>
