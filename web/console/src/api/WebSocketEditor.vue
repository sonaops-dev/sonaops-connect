<script setup lang="ts">
import { Button, Input, InputNumber } from '@arco-design/web-vue'
import type { WebSocketLimits, WebSocketPolicy } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
import ProjectionEditor from './ProjectionEditor.vue'
import SchemaEditor from './SchemaEditor.vue'

const props = defineProps<{ policy: WebSocketPolicy }>()
const directions = ['client_to_upstream', 'upstream_to_client'] as const
const limits = [
  ['max_message_bytes', 'workspace.websocket.messageBytes'],
  ['max_messages', 'workspace.websocket.messages'],
  ['max_bytes', 'workspace.websocket.totalBytes'],
  ['max_duration_ms', 'workspace.websocket.duration'],
  ['idle_timeout_ms', 'workspace.websocket.idle'],
  ['heartbeat_interval_ms', 'workspace.websocket.heartbeat'],
  ['write_timeout_ms', 'workspace.websocket.write'],
] as const satisfies ReadonlyArray<readonly [keyof WebSocketLimits, string]>

function addOrigin() {
  const origins = (props.policy.allowed_origins ??= [])
  origins.push('')
}
</script>

<template>
  <div class="form-grid">
    <label
      v-for="[field, label] in limits"
      :key="field"
    >
      {{ t(label) }}
      <InputNumber
        :placeholder="t('forms.enterNumber')"
        v-model="policy[field]"
        :input-attrs="{ required: true }"
        :precision="0"
        :min="1"
      />
    </label>
    <div class="full">
      <label
        v-for="(_, index) in policy.allowed_origins"
        :key="index"
      >
        {{ t('workspace.websocket.origin') }}
        <Input
          v-model.trim="policy.allowed_origins![index]"
          placeholder="https://app.example.com"
          :input-attrs="{ required: true }"
        />
        <Button
          html-type="button"
          @click="policy.allowed_origins!.splice(index, 1)"
        >
          {{ t('common.remove') }}
        </Button>
      </label>
      <Button
        html-type="button"
        @click="addOrigin"
        >{{ t('workspace.websocket.addOrigin') }}</Button
      >
    </div>
  </div>
  <section
    v-for="direction in directions"
    :key="direction"
  >
    <h3>
      {{
        direction === 'client_to_upstream'
          ? t('workspace.websocket.client')
          : t('workspace.websocket.server')
      }}
    </h3>
    <SchemaEditor
      :schema="policy[direction].input"
      :label="t('workspace.websocket.messageInput')"
    />
    <SchemaEditor
      :schema="policy[direction].output"
      :label="t('workspace.websocket.messageOutput')"
    />
    <ProjectionEditor
      :projection="policy[direction].mapping"
      :label="t('workspace.websocket.mapping')"
    />
  </section>
</template>
