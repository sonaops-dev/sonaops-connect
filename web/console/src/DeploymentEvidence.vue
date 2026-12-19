<script setup lang="ts">
import StatusText from '../../shared/src/StatusText.vue'
import { TypographyText } from '@arco-design/web-vue'
import { computed } from 'vue'
import { timestamp } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import type { Deployment } from './consoleAPI'
import { deploymentLabels } from './deploymentPresentation'

const props = defineProps<{ deployment: Deployment; current?: boolean }>()
const ready = computed(() => props.deployment.instances.filter((row) => row.ready).length)
const lastConfirmation = computed(() =>
  props.deployment.instances.reduce(
    (latest, row) =>
      row.confirmed_at && Date.parse(row.confirmed_at) > Date.parse(latest || '1970-01-01')
        ? row.confirmed_at
        : latest,
    '',
  ),
)
</script>

<template>
  <section class="deployment-evidence">
    <header>
      <h3>{{ t(current ? 'deployment.currentState' : 'deployment.historicalState') }}</h3>
      <StatusText
        :status="deploymentLabels[deployment.status].status"
        :text="t(deploymentLabels[deployment.status].text)"
      />
    </header>
    <details
      v-if="deployment.instances.length"
      :open="deployment.status !== 'effective'"
    >
      <summary>
        {{
          t(current ? 'deployment.onlineCount' : 'deployment.confirmedCount', {
            ready,
            total: deployment.instances.length,
          })
        }}
        <span v-if="!current && lastConfirmation && deployment.status === 'effective'">
          · {{ timestamp(lastConfirmation) }}</span
        >
      </summary>
      <ul>
        <li
          v-for="row in deployment.instances"
          :key="row.id"
        >
          <header>
            <span>{{ row.name }}</span>
            <StatusText
              :status="row.ready ? 'success' : 'warning'"
              :text="t(row.ready ? 'deployment.ready' : 'deployment.notReady')"
            />
          </header>
          <p v-if="row.confirmed_at">
            {{ t('deployment.confirmedAt') }} · {{ timestamp(row.confirmed_at) }}
          </p>
          <p v-else-if="row.last_seen">
            {{ t(current ? 'deployment.lastSeen' : 'deployment.lastReported') }} ·
            {{ timestamp(row.last_seen) }}
          </p>
          <p
            v-if="row.error"
            class="error-notice"
          >
            {{ row.error }}
          </p>
          <details class="diagnostics">
            <summary>{{ t('deployment.diagnostics') }}</summary>
            <dl>
              <dt>{{ t('deployment.instanceID') }}</dt>
              <dd>
                <TypographyText copyable>{{ row.id }}</TypographyText>
              </dd>
              <dt>{{ t('deployment.generation') }}</dt>
              <dd>{{ row.loaded_generation }} / {{ row.required_generation }}</dd>
              <dt>{{ t('deployment.loadedDigest') }}</dt>
              <dd>
                <code>{{ row.snapshot_digest || '-' }}</code>
              </dd>
              <dt>{{ t('deployment.expectedDigest') }}</dt>
              <dd>
                <code>{{ row.expected_digest }}</code>
              </dd>
            </dl>
          </details>
        </li>
      </ul>
    </details>
    <p v-else>{{ t(current ? 'deployment.noOnlineInstances' : 'deployment.noTargets') }}</p>
  </section>
</template>

<style scoped>
.deployment-evidence {
  display: grid;
  gap: 8px;
  overflow-wrap: anywhere;
}
header {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
summary {
  cursor: pointer;
  color: rgb(var(--primary-6));
  line-height: 24px;
}
dd,
ul {
  margin: 0;
}
ul {
  list-style: none;
  padding: 0;
}
li {
  display: grid;
  gap: 6px;
  padding-block: 12px;
  border-top: 1px solid var(--color-border-2);
  margin-top: 8px;
}
p,
dt {
  color: var(--color-text-2);
}
.diagnostics summary {
  color: var(--color-text-2);
}
dl {
  display: grid;
  grid-template-columns: minmax(90px, 25%) minmax(0, 1fr);
  gap: 8px 16px;
  margin: 8px 0 0;
}
</style>
