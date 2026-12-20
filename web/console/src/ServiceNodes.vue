<script setup lang="ts">
import { shallowRef } from 'vue'
import { Button, FormItem, Input, InputNumber, Select } from '@arco-design/web-vue'
import type { ServiceDraft } from './useServiceDraft'
import { t } from '../../shared/src/locale'
import type { ServiceNode } from './consoleAPI'
import { newNode } from './servicePresentation'

const { draft } = defineProps<{ draft: ServiceDraft }>()
const roles = ['primary', 'backup', 'disabled'] as const
const balances = ['weighted_round_robin', 'least_connections'] as const
const checks = {
  health_interval_ms: [1000, 300000],
  health_timeout_ms: [100, 10000],
  unhealthy_threshold: [1, 100],
  healthy_threshold: [1, 100],
} as const
const removed = shallowRef<{ index: number; node: ServiceNode }>()
function remove(index: number) {
  const [node] = draft.nodes.splice(index, 1)
  removed.value = { index, node }
}
function undo() {
  if (!removed.value) return
  draft.nodes.splice(removed.value.index, 0, removed.value.node)
  removed.value = undefined
}
function switchScheme(scheme: ServiceDraft['scheme']) {
  const previous = newNode(draft.scheme).port
  for (const node of draft.nodes)
    if (!node.host && node.port === previous) node.port = newNode(scheme).port
  draft.scheme = scheme
}
function nodeError(index: number) {
  const { host, port } = draft.nodes[index]
  if (host.includes(':')) {
    try {
      if (
        /^::ffff:[a-f0-9]{1,4}:[a-f0-9]{1,4}$/.test(host) ||
        new URL('https://[' + host + ']').hostname !== '[' + host + ']'
      )
        return t('nodes.invalidHost')
    } catch {
      return t('nodes.invalidHost')
    }
  } else if (
    host.length > 253 ||
    host.split('.').some((label) => !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
  ) {
    return t('nodes.invalidHost')
  }
  if (draft.nodes.slice(0, index).some((n) => n.host === host && n.port === port))
    return t('nodes.duplicate')
}
function integer(min: number, max: number) {
  return {
    required: true,
    type: 'number' as const,
    min,
    max,
    message: t('nodes.range', { min, max }),
  }
}
</script>
<template>
  <FormItem
    field="scheme"
    :label="t('nodes.scheme')"
  >
    <Select
      :model-value="draft.scheme"
      :options="[
        { value: 'https', label: 'HTTPS' },
        { value: 'http', label: 'HTTP' },
      ]"
      @change="(value) => switchScheme(value as ServiceDraft['scheme'])"
    />
  </FormItem>
  <FormItem
    field="balance"
    :label="t('nodes.balance')"
  >
    <Select
      v-model="draft.balance"
      :options="balances.map((value) => ({ value, label: t(`nodes.${value}`) }))"
    />
    <template #extra>{{
      t(draft.balance === 'least_connections' ? 'nodes.leastHint' : 'nodes.weightHint')
    }}</template>
  </FormItem>
  <div class="full nodes">
    <header>
      <h2>{{ t('nodes.title', { count: draft.nodes.length }) }}</h2>
      <Button
        :disabled="draft.nodes.length >= 32"
        @click="draft.nodes.push(newNode(draft.scheme))"
        >{{ t('nodes.add') }}</Button
      >
      <Button
        v-if="removed"
        :disabled="draft.nodes.length >= 32"
        @click="undo"
        >{{ t('nodes.undo') }}</Button
      >
    </header>
    <p>{{ t('nodes.hint') }}</p>
    <div
      v-for="(node, i) in draft.nodes"
      :key="i"
      class="node"
    >
      <FormItem
        :field="`nodes.${i}.host`"
        :label="t('nodes.host')"
        :rules="{
          required: true,
          message: t('nodes.invalidHost'),
          validator: (_, done) => done(nodeError(i)),
        }"
        validate-trigger="blur"
      >
        <Input
          :model-value="node.host"
          @update:model-value="(value) => (node.host = value.trim().toLowerCase())"
          placeholder="service.example.com"
          :input-attrs="{ 'aria-label': t('nodes.host') + ' ' + (i + 1) }"
        />
      </FormItem>
      <FormItem
        :field="`nodes.${i}.port`"
        :label="t('nodes.port')"
        :rules="integer(1, 65535)"
        ><InputNumber
          v-model="node.port"
          :precision="0"
          hide-button
      /></FormItem>
      <FormItem
        :field="`nodes.${i}.weight`"
        :label="t('nodes.weight')"
        :rules="integer(1, 100)"
        ><InputNumber
          v-model="node.weight"
          :precision="0"
          hide-button
      /></FormItem>
      <FormItem
        :field="`nodes.${i}.role`"
        :label="t('nodes.role')"
        :rules="{
          validator: (_, done) =>
            done(
              i === 0 && !draft.nodes.some((n) => n.role === 'primary')
                ? t('nodes.requirePrimary')
                : undefined,
            ),
        }"
      >
        <Select
          v-model="node.role"
          :options="roles.map((value) => ({ value, label: t(`nodes.${value}`) }))"
        />
      </FormItem>
      <Button
        class="remove"
        :disabled="draft.nodes.length === 1"
        :aria-label="t('common.remove') + ' ' + (i + 1)"
        @click="remove(i)"
        >{{ t('common.remove') }}</Button
      >
    </div>
  </div>
  <header class="full">
    <h2>{{ t('nodes.health') }}</h2>
    <p>{{ t('nodes.healthHint') }}</p>
  </header>
  <FormItem
    field="health_path"
    class="full"
    :label="t('serviceChanges.healthCheckPath')"
    :rules="{ match: /^\/[^?#{}]*$/, message: t('serviceForm.literalPath') }"
  >
    <Input
      v-model.trim="draft.health_path"
      placeholder="/health"
      :input-attrs="{ 'aria-label': t('serviceChanges.healthCheckPath') }"
    />
  </FormItem>
  <FormItem
    v-for="([min, max], key) in checks"
    :key="key"
    :field="key"
    :label="t(`nodes.${key}`)"
    :rules="[
      integer(min, max),
      {
        validator: (_, done) =>
          done(
            key === 'health_timeout_ms' && draft.health_timeout_ms > draft.health_interval_ms
              ? t('nodes.timeoutLimit')
              : undefined,
          ),
      },
    ]"
  >
    <InputNumber
      v-model="draft[key]"
      :precision="0"
      hide-button
    />
  </FormItem>
</template>
<style scoped>
.full {
  grid-column: 1/-1;
}
.nodes {
  display: grid;
  gap: 12px;
  container-type: inline-size;
}
header {
  display: flex;
  gap: 8px;
  align-items: center;
  flex-wrap: wrap;
}
p {
  margin: 0;
  color: var(--color-text-2);
  line-height: 22px;
}
.node {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 80px 76px 130px auto;
  align-items: start;
  gap: 8px;
}
.node .arco-form-item {
  margin: 0;
}
.remove {
  margin-top: 30px;
}
@container (max-width:575px) {
  .node {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }
  .node > :first-child {
    grid-column: 1/-1;
  }
  .node + .node {
    border-top: 1px solid var(--color-border-2);
    padding-top: 12px;
  }
}
</style>
