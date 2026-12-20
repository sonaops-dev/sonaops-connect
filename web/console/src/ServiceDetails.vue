<script setup lang="ts">
import { computed, ref } from 'vue'
import { Alert, Button, TabPane, Tabs } from '@arco-design/web-vue'
import { timestamp } from '../../shared/src/api'
import { t } from '../../shared/src/locale'
import CopyButton from '../../shared/src/CopyButton.vue'
import StatusText from '../../shared/src/StatusText.vue'
import DependencyExplorer from './DependencyExplorer.vue'
import ServiceAPIReferences from './ServiceAPIReferences.vue'
import ServiceChanges from './ServiceChanges.vue'
import ServiceDeployment from './ServiceDeployment.vue'
import ServiceHistory from './ServiceHistory.vue'
import ServiceProbeResult from './ServiceProbeResult.vue'
import { useConsoleAccess } from './access'
import { milliseconds } from './serviceComparison'
import {
  callerIdentityOptions,
  nodeAddress,
  serviceAddress,
  serviceAuthOptions,
} from './servicePresentation'
import type { AuthProfile, Service, ServiceProbe } from './consoleAPI'

const props = defineProps<{
  selected: Service
  profiles: AuthProfile[]
  detailTab: string
  blocked: boolean
  changed: boolean
  probeEvidence?: { result: ServiceProbe; testedAt: string }
}>()
const emit = defineEmits<{
  tab: [tab: string]
  open: [dialog: 'apply' | 'auth-profiles' | 'credentials']
  restored: []
}>()
const access = useConsoleAccess()
const historyPanel = ref<InstanceType<typeof ServiceHistory>>()
defineExpose({ isBusy: () => historyPanel.value?.isBusy() ?? false })

const shownConfig = computed(() => props.selected.published_config ?? props.selected)
const shownAddress = computed(() => serviceAddress(shownConfig.value))
const connectionTimeout = computed(() => {
  const timeout = shownConfig.value.governance?.timeout_ms
  return timeout ? milliseconds(timeout) : t('serviceChanges.notConfigured')
})
const shownAuthentication = computed(
  () =>
    serviceAuthOptions().find((option) => option.value === shownConfig.value.authentication.type)
      ?.label,
)
const shownCallerIdentity = computed(
  () =>
    callerIdentityOptions().find(
      (option) => option.value === shownConfig.value.caller_identity.type,
    )?.label,
)
function profileName(id: string) {
  return (
    props.profiles.find((profile) => profile.id === id)?.name ??
    t('serviceChanges.profileUnavailable')
  )
}
const usesSigningKey = computed(
  () =>
    props.selected.caller_identity.type === 'signed_jwt' ||
    props.selected.published_config?.caller_identity.type === 'signed_jwt',
)
const canRotate = computed(() => access.can('credentials:rotate', 'service', props.selected.id))
const canRestore = computed(
  () =>
    access.can('services:restore', 'service', props.selected.id) &&
    access.can('services:write', 'service', props.selected.id),
)
</script>

<template>
  <div>
    <Alert
      v-if="changed"
      type="warning"
      role="status"
      >{{ t('pageView.recordChanged') }}</Alert
    >
    <p
      v-if="selected.description"
      class="service-status muted"
    >
      {{ selected.description }}
    </p>
    <Tabs
      :active-key="detailTab"
      @change="emit('tab', String($event))"
      lazy-load
      class="service-tabs"
    >
      <TabPane
        key="overview"
        :title="t('common.overview')"
      >
        <div class="service-tab-content">
          <div class="connection-overview">
            <section class="service-card">
              <h2>{{ t('serviceForm.connection') }}</h2>
              <dl class="service-fields">
                <div class="endpoint">
                  <dt>
                    {{
                      t(
                        selected.published
                          ? 'services.publishedAddress'
                          : 'serviceForm.serviceAddress',
                      )
                    }}
                  </dt>
                  <dd
                    v-for="node in shownConfig.nodes"
                    :key="nodeAddress(shownConfig.scheme, node)"
                  >
                    <code>{{ nodeAddress(shownConfig.scheme, node) }}</code>
                    <span
                      >{{ t(`nodes.${node.role}`) }} · {{ t('nodes.weight') }}
                      {{ node.weight }}</span
                    >
                    <CopyButton
                      :value="nodeAddress(shownConfig.scheme, node)"
                      :name="t('serviceForm.serviceAddress')"
                    />
                  </dd>
                </div>
                <div>
                  <dt>{{ t('serviceForm.serviceIdentifier') }}</dt>
                  <dd>
                    <code>{{ shownConfig.identifier }}</code
                    ><CopyButton
                      v-if="shownConfig.identifier"
                      :value="shownConfig.identifier"
                      :name="t('serviceForm.serviceIdentifier')"
                    />
                  </dd>
                </div>
                <div>
                  <dt>{{ t('nodes.balance') }}</dt>
                  <dd>{{ t(`nodes.${shownConfig.balance}`) }}</dd>
                </div>
                <div
                  v-for="key in [
                    'health_interval_ms',
                    'health_timeout_ms',
                    'unhealthy_threshold',
                    'healthy_threshold',
                  ] as const"
                  :key="key"
                >
                  <dt>{{ t(`nodes.${key}`) }}</dt>
                  <dd>{{ shownConfig[key] }}</dd>
                </div>
                <div>
                  <dt>{{ t('serviceChanges.healthCheckPath') }}</dt>
                  <dd>
                    <code v-if="shownConfig.health_path">{{ shownConfig.health_path }}</code>
                    <code v-else>HEAD /</code>
                  </dd>
                </div>
                <div>
                  <dt>{{ t('serviceAuth.title') }}</dt>
                  <dd>{{ shownAuthentication }}</dd>
                </div>
                <div>
                  <dt>{{ t('serviceChanges.allowedCidrs') }}</dt>
                  <dd>
                    <code v-if="shownConfig.allow_cidrs?.length">{{
                      shownConfig.allow_cidrs.join(', ')
                    }}</code>
                    <span v-else>{{ t('common.unrestricted') }}</span>
                  </dd>
                </div>
              </dl>
            </section>
            <div class="operations">
              <section
                v-if="probeEvidence"
                class="service-card"
              >
                <h2>
                  {{ t('services.connectionTest') }} · {{ timestamp(probeEvidence.testedAt) }}
                </h2>
                <ServiceProbeResult :result="probeEvidence.result" />
                <small>{{ t('services.probeScopeHint') }}</small>
              </section>
              <ServiceDeployment
                v-if="selected.published && detailTab === 'overview'"
                :key="selected.id + ':' + selected.published_config?.revision"
                class="service-card"
                :service-id="selected.id"
                :target-address="shownAddress"
              />
              <section class="service-card">
                <h2>{{ t('workspace.policy') }}</h2>
                <dl class="policy-fields">
                  <div>
                    <dt>{{ t('governance.serviceTimeoutCap') }}</dt>
                    <dd>{{ connectionTimeout }}</dd>
                  </div>
                  <div>
                    <dt>{{ t('serviceForm.circuitBreakerFailures') }}</dt>
                    <dd>
                      {{ shownConfig.breaker_failures || t('serviceChanges.platformDefault') }}
                    </dd>
                  </div>
                  <div>
                    <dt>{{ t('serviceForm.circuitBreakerCooldown') }}</dt>
                    <dd>
                      {{
                        shownConfig.breaker_cooldown_ms
                          ? milliseconds(shownConfig.breaker_cooldown_ms)
                          : t('serviceChanges.platformDefault')
                      }}
                    </dd>
                  </div>
                </dl>
              </section>
            </div>
          </div>
          <section
            v-if="selected.pending_changes"
            class="panel"
          >
            <div class="panel-title">
              <h2>{{ t('services.pendingChanges') }}</h2>
              <Button
                v-if="selected.can_apply"
                type="primary"
                :disabled="blocked"
                :aria-label="t('services.previewApply')"
                @click="emit('open', 'apply')"
              >
                {{ t('services.previewApply') }}
              </Button>
            </div>
            <div class="service-content">
              <p class="muted change-description">
                {{
                  t(
                    selected.can_apply
                      ? 'services.preflightHelp'
                      : 'services.applyPermissionRequired',
                  )
                }}
              </p>
              <ServiceChanges
                :current="selected.published_config"
                :next="selected"
                :current-label="t('services.targetConfiguration')"
                :next-label="t('services.proposedConfig')"
                :profiles="profiles"
              />
            </div>
          </section>
        </div>
      </TabPane>
      <TabPane
        key="apis"
        :title="t('services.referencedApiCount', { count: selected.referenced_apis.length })"
      >
        <DependencyExplorer
          kind="service"
          :id="selected.id"
        />
        <ServiceAPIReferences
          :key="selected.id"
          :service-id="selected.id"
          :references="selected.referenced_apis"
          :can-read="access.can('apis:read')"
          :is-admin="access.isAdmin()"
        />
      </TabPane>
      <TabPane
        key="auth"
        :title="t('services.authenticationAndCredentials')"
      >
        <section class="panel">
          <div class="service-detail">
            <div>
              <h3>{{ t('serviceAuth.title') }}</h3>
              <span>{{ shownAuthentication }}</span>
            </div>
            <div>
              <h3>{{ t('serviceAuth.identity') }}</h3>
              <span>{{ shownCallerIdentity }}</span>
            </div>
            <div v-if="shownConfig.authentication.profile_id">
              <h3>{{ t('serviceAuth.profile') }}</h3>
              <span>{{ profileName(shownConfig.authentication.profile_id) }}</span>
            </div>
            <div v-if="shownConfig.client_tls">
              <h3>{{ t('serviceAuth.clientCertificateProfile') }}</h3>
              <span>{{ profileName(shownConfig.client_tls.profile_id) }}</span>
            </div>
            <div v-if="usesSigningKey">
              <h3>{{ t('services.signingKey') }}</h3>
              <StatusText
                :status="selected.has_active_credential ? 'success' : 'warning'"
                :text="
                  t(selected.has_active_credential ? 'services.activeKey' : 'services.noActiveKey')
                "
              />
            </div>
          </div>
          <div class="service-detail-actions action-row">
            <Button
              v-if="canRotate"
              :disabled="blocked"
              @click="emit('open', 'auth-profiles')"
              >{{ t('serviceAuth.profiles') }}</Button
            >
            <Button
              v-if="usesSigningKey && canRotate"
              :disabled="blocked"
              @click="emit('open', 'credentials')"
              >{{ t('serviceCredentials.signingCredentials') }}</Button
            >
          </div>
        </section>
      </TabPane>
      <TabPane
        key="history"
        :title="t('services.history')"
      >
        <ServiceHistory
          :key="selected.id + ':' + selected.published_config?.revision"
          ref="historyPanel"
          :service="selected"
          :profiles="profiles"
          :can-restore="canRestore"
          :blocked="blocked"
          @restored="emit('restored')"
        />
      </TabPane>
    </Tabs>
  </div>
</template>

<style scoped>
.service-status {
  margin: 0 0 12px;
  line-height: 22px;
  overflow-wrap: anywhere;
}
.service-tabs {
  container: detail / inline-size;
}
.service-tabs :deep(.arco-tabs-nav) {
  background: var(--color-bg-2);
  border-radius: 8px;
  padding-inline: 4px;
}
.service-tabs :deep(.arco-tabs-content) {
  padding-block-start: 16px;
}
.service-tab-content,
.connection-overview,
.operations {
  display: grid;
  gap: 16px;
  grid-template-columns: minmax(0, 1fr);
  align-content: start;
}
.service-card,
.service-tabs :deep(.history-content) {
  padding: 20px;
  background: var(--color-bg-2);
  border-radius: 8px;
  min-width: 0;
}
.service-tabs :deep(.panel) {
  border: none;
  border-radius: 8px;
}
.service-card h2 {
  display: flex;
  align-items: center;
  gap: 8px;
}
.service-fields,
.policy-fields {
  margin: 16px 0 0;
  display: grid;
  gap: 16px;
  line-height: 22px;
  overflow-wrap: anywhere;
}
.service-fields {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.service-card dt {
  color: var(--color-text-2);
}
.service-card dd {
  margin: 4px 0 0;
}
.endpoint {
  grid-column: 1/-1;
  border-bottom: 1px solid var(--color-border-2);
  padding-bottom: 12px;
}
.endpoint dd {
  display: flex;
  align-items: center;
  gap: 8px;
}
.endpoint code {
  user-select: all;
}
.policy-fields {
  grid-template-columns: minmax(0, 1fr);
  gap: 8px;
}
.policy-fields > div {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 16px;
}
.policy-fields dd {
  margin: 0;
}
.policy-fields dt {
  flex: 0 1 160px;
}
@container detail (min-width: 900px) {
  .connection-overview {
    grid-template-columns: minmax(0, 3fr) minmax(360px, 2fr);
    align-items: start;
  }
}
@container detail (max-width: 500px) {
  .service-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
.service-content,
.service-detail,
.service-detail-actions {
  padding: 16px 20px;
}
.service-detail {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 230px), 1fr));
  gap: 16px;
}
.service-detail h3 {
  font-weight: 400;
  margin-bottom: 4px;
}
.service-detail code {
  overflow-wrap: anywhere;
}
.change-description {
  margin: 0 0 8px;
}
</style>
