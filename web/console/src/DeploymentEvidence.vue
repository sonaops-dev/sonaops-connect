<script setup lang="ts">
import { Badge, Tag } from '@arco-design/web-vue'
import { timestamp } from '../../shared/src/api'
import EmptyState from '../../shared/src/EmptyState.vue'
import { t } from '../../shared/src/locale'
import type { Deployment } from './consoleAPI'
import { deploymentLabels } from './deploymentPresentation'

defineProps<{ deployment: Deployment; current?: boolean }>()
</script>

<template>
  <section class="deployment-evidence">
    <div class="action-row">
      <h3>{{ t(current ? 'deployment.currentState' : 'deployment.historicalState') }}</h3>
      <Badge
        :status="deploymentLabels[deployment.status].status"
        :text="t(deploymentLabels[deployment.status].text)"
      />
    </div>
    <ul v-if="deployment.instances.length">
      <li
        v-for="instance in deployment.instances"
        :key="instance.id"
      >
        <div class="action-row">
          <code>{{ instance.id }}</code>
          <Tag :color="instance.ready ? 'green' : 'orange'">
            {{ t(instance.ready ? 'deployment.ready' : 'deployment.notReady') }}
          </Tag>
        </div>
        <dl>
          <div>
            <dt>{{ t('deployment.generation') }}</dt>
            <dd>{{ instance.loaded_generation }} / {{ instance.required_generation }}</dd>
          </div>
          <div v-if="!current && instance.confirmed_at">
            <dt>{{ t('deployment.confirmedAt') }}</dt>
            <dd>{{ timestamp(instance.confirmed_at) }}</dd>
          </div>
          <div v-else-if="instance.last_seen">
            <dt>{{ t(current ? 'deployment.lastSeen' : 'deployment.lastReported') }}</dt>
            <dd>{{ timestamp(instance.last_seen) }}</dd>
          </div>
        </dl>
        <p
          v-if="instance.error"
          class="error-notice"
        >
          {{ instance.error }}
        </p>
      </li>
    </ul>
    <EmptyState
      v-else
      :description="t(current ? 'deployment.noOnlineInstances' : 'deployment.noTargets')"
    />
  </section>
</template>

<style scoped>
.deployment-evidence {
  display: grid;
  gap: 8px;
}
.deployment-evidence h3 {
  margin: 0;
}
.deployment-evidence ul {
  list-style: none;
  margin: 0;
  padding: 0;
}
.deployment-evidence li {
  border-top: 1px solid var(--line);
  padding: 12px 0 8px;
}
.deployment-evidence code {
  overflow-wrap: anywhere;
}
.deployment-evidence dl {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 20px;
  margin: 8px 0 0;
}
.deployment-evidence dt {
  color: var(--color-text-2);
}
.deployment-evidence dd {
  margin: 0;
}
</style>
