<script setup lang="ts">
import { ref } from 'vue'
import { Button, Input } from '@arco-design/web-vue'
import { IconPlus, IconDelete } from '@arco-design/web-vue/es/icon'
import type { WebSocketPolicy } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import { ui } from './schemaTools'
import LimitField from '../../../shared/src/LimitField.vue'
import SchemaEditor from './SchemaEditor.vue'
import ProjectionEditor from './ProjectionEditor.vue'

const props = defineProps<{ policy: WebSocketPolicy }>()
const directions = ['client_to_upstream', 'upstream_to_client'] as const
const parts = ['input', 'output', 'mapping'] as const
const current = ref<(typeof directions)[number]>(directions[0])
const part = ref<(typeof parts)[number]>('input')
const titles = {
  input: 'workspace.websocket.messageInput',
  output: 'workspace.websocket.messageOutput',
  mapping: 'workspace.websocket.mapping',
} as const
function addOrigin() {
  const origins = (props.policy.allowed_origins ??= [])
  origins.push('')
}
</script>
<template>
  <div class="socket">
    <div class="limits">
      <section>
        <h3>{{ ui('消息与容量', 'Message limits') }}</h3>
        <div class="sizes">
          <LimitField
            :label="ui('单条消息上限', 'Message size')"
            kind="bytes"
            :min="1"
            :max="1048576"
            v-model="policy.max_message_bytes"
          />
          <LimitField
            :label="t('workspace.websocket.totalBytes')"
            kind="bytes"
            :min="Math.max(1, policy.max_message_bytes)"
            :max="1073741824"
            v-model="policy.max_bytes"
          />
          <LimitField
            :label="t('workspace.websocket.messages')"
            kind="count"
            :min="1"
            :max="1000000"
            v-model="policy.max_messages"
          />
        </div>
      </section>
      <section>
        <h3>{{ ui('会话与超时', 'Session timeouts') }}</h3>
        <div class="times">
          <LimitField
            :label="t('workspace.websocket.duration')"
            kind="time"
            :min="100"
            :max="3600000"
            v-model="policy.max_duration_ms"
          />
          <LimitField
            :label="t('workspace.websocket.idle')"
            kind="time"
            :min="200"
            :max="Math.min(policy.max_duration_ms, 300000)"
            v-model="policy.idle_timeout_ms"
          />
          <LimitField
            :label="t('workspace.websocket.heartbeat')"
            kind="time"
            :min="100"
            :max="Math.min(policy.idle_timeout_ms - 1, 30000)"
            v-model="policy.heartbeat_interval_ms"
          />
          <LimitField
            :label="t('workspace.websocket.write')"
            kind="time"
            :min="100"
            :max="Math.min(policy.max_duration_ms, 30000)"
            v-model="policy.write_timeout_ms"
          />
        </div>
      </section>
    </div>
    <div class="origins">
      <strong>{{ t('workspace.websocket.origin') }}</strong>
      <div
        v-for="(_, index) in policy.allowed_origins"
        :key="index"
        class="origin"
      >
        <Input
          v-model.trim="policy.allowed_origins![index]"
          placeholder="https://app.example.com"
          :input-attrs="{
            required: true,
            'aria-label': t('workspace.websocket.origin') + ' ' + (index + 1),
          }"
        />
        <Button
          :aria-label="t('common.remove')"
          @click="policy.allowed_origins!.splice(index, 1)"
          ><template #icon><IconDelete /></template
        ></Button>
      </div>
      <Button
        type="text"
        size="small"
        :disabled="(policy.allowed_origins?.length ?? 0) >= 16"
        @click="addOrigin"
        ><template #icon><IconPlus /></template>{{ t('workspace.websocket.addOrigin') }}</Button
      >
    </div>
    <div class="message-bar">
      <h3>{{ ui('消息处理', 'Message handling') }}</h3>
      <div class="directions">
        <Button
          v-for="dir in directions"
          :key="dir"
          size="small"
          :aria-pressed="current === dir"
          @click="current = dir"
          >{{
            t(
              dir === 'client_to_upstream'
                ? 'workspace.websocket.client'
                : 'workspace.websocket.server',
            )
          }}</Button
        >
      </div>
    </div>
    <div class="parts">
      <button
        type="button"
        v-for="item in parts"
        :key="item"
        :aria-pressed="part === item"
        @click="part = item"
      >
        {{ t(titles[item]) }}
      </button>
    </div>
    <template
      v-for="dir in directions"
      :key="dir"
    >
      <div
        v-for="item in parts"
        :key="item"
        v-show="current === dir && part === item"
        @reveal-field="
          () => {
            current = dir
            part = item
          }
        "
      >
        <ProjectionEditor
          v-if="item === 'mapping'"
          message
          :schema="policy[dir].output"
          :projection="policy[dir].mapping"
          :label="t(titles[item])"
        />
        <SchemaEditor
          v-else
          :schema="policy[dir][item]"
          :label="t(titles[item])"
          message-root
        />
      </div>
    </template>
  </div>
</template>
<style scoped>
.socket {
  container-type: inline-size;
  min-width: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 16px;
}
.limits,
.sizes,
.times {
  display: grid;
  gap: 16px;
  align-items: start;
  grid-template-columns: minmax(0, 1fr);
}
.sizes,
.times {
  grid-template-columns: repeat(auto-fit, minmax(min(175px, 100%), 1fr));
}
@container (min-width:1440px) {
  .limits {
    grid-template-columns: minmax(0, 3fr) minmax(0, 4fr);
    gap: 28px;
  }
}
h3 {
  font-size: 15px;
  margin: 0;
}
.limits h3 {
  margin-bottom: 14px;
}
.origins,
.origin,
.directions,
.parts,
.message-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.origin {
  flex-wrap: nowrap;
  width: min(360px, 100%);
}
.origins {
  font-size: 13px;
}
.message-bar {
  gap: 20px;
  border-top: 1px solid var(--line);
  padding-top: 20px;
}
.directions {
  gap: 3px;
  padding: 3px;
  background: var(--color-fill-2);
  border-radius: 6px;
}
.directions button {
  background: transparent;
  border: 0;
  border-radius: 4px;
  color: var(--color-text-2);
}
.directions button[aria-pressed='true'] {
  background: var(--color-bg-2);
  color: rgb(var(--primary-6));
  box-shadow: 0 1px 4px #0001;
}
.parts {
  border-bottom: 1px solid var(--line);
  gap: 18px;
}
.parts button {
  border: 0;
  border-bottom: 2px solid transparent;
  background: none;
  color: var(--color-text-2);
  padding: 0 0 10px;
  cursor: pointer;
  font: inherit;
}
.parts button[aria-pressed='true'] {
  color: rgb(var(--primary-6));
  border-color: currentColor;
  font-weight: 600;
}
</style>
