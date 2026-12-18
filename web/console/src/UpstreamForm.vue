<script setup lang="ts">
import SuggestKey from './SuggestKey.vue'
import { t } from '../../shared/src/locale'
import { Collapse, CollapseItem, FormItem, Input, Textarea } from '@arco-design/web-vue'
import { IconDown } from '@arco-design/web-vue/es/icon'
import GovernanceFields from '../../shared/src/GovernanceFields.vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import BackendAuthEditor from './BackendAuthEditor.vue'
import type { AuthProfile, UpstreamInput } from './consoleAPI'

defineProps<{ draft: UpstreamInput; editing?: boolean; profiles?: AuthProfile[] }>()
const networks = defineModel<string>('networks', { required: true })
</script>

<template>
  <div class="upstream-form">
    <section class="upstream-fields">
      <h3 class="full">{{ t('apiUx.basicInfo') }}</h3>
      <p
        v-if="editing"
        class="full muted metadata-help"
      >
        {{ t('upstreams.metadataSaveHelp') }}
      </p>
      <FormItem
        :label="t('upstreamForm.upstreamName')"
        required
      >
        <Input
          v-model.trim="draft.name"
          :placeholder="t('upstreamForm.nameExample')"
          :input-attrs="{ required: true, 'aria-label': t('upstreamForm.upstreamName') }"
          :max-length="120"
        />
      </FormItem>
      <FormItem :label="t('upstreamForm.upstreamIdentifier')">
        <Input
          v-model.trim="draft.identifier"
          :readonly="editing"
          :max-length="63"
          :input-attrs="{
            pattern: '[a-z](?:[a-z0-9]|-)*',
            'aria-label': t('upstreamForm.upstreamIdentifier'),
            'aria-describedby': 'upstream-identifier-help',
          }"
          placeholder="orders-service"
          ><template #suffix
            ><SuggestKey
              v-if="!editing"
              v-model="draft.identifier"
              :name="draft.name"
              prefix="service" /></template
        ></Input>
        <template #extra>
          <span id="upstream-identifier-help">{{
            t('upstreamForm.useTheSameIdentifierInEachDeploymentTo')
          }}</span>
        </template>
      </FormItem>
      <FormItem
        class="full"
        :label="t('upstreamForm.serviceAddress')"
        required
      >
        <Input
          v-model.trim="draft.address"
          :input-attrs="{
            type: 'url',
            required: true,
            maxlength: 2048,
            'aria-label': t('upstreamForm.serviceAddress'),
            'aria-describedby': 'upstream-address-help',
          }"
          placeholder="https://service.example.com"
        />
        <template #extra>
          <span id="upstream-address-help">
            {{ t('upstreamForm.useHttpOrHttpsWithAnOptionalPort') }}
            {{ t('upstreamForm.addressTakesEffectOnDeployment') }}
          </span>
        </template>
      </FormItem>
      <FormItem
        class="full"
        :label="t('upstreamForm.optionalDescription')"
      >
        <Textarea
          v-model.trim="draft.description"
          :placeholder="t('upstreamForm.descriptionExample')"
          :max-length="4000"
          :textarea-attrs="{ 'aria-label': t('common.description') }"
          :auto-size="{ minRows: 2 }"
        />
      </FormItem>
    </section>
    <BackendAuthEditor
      :draft="draft"
      :profiles="profiles ?? []"
    />
    <Collapse
      class="upstream-advanced"
      :bordered="false"
      expand-icon-position="right"
    >
      <template #expand-icon="{ active }"
        ><IconDown :class="{ 'upstream-advanced-open': active }"
      /></template>
      <CollapseItem
        :header="t('routeForm.advancedSettings')"
        key="advanced"
      >
        <div class="upstream-fields">
          <FormItem
            class="full"
            :label="t('upstreamChanges.allowedCidrs')"
          >
            <Textarea
              v-model="networks"
              :textarea-attrs="{
                'aria-label': t('upstreamChanges.allowedCidrs'),
                'aria-describedby': 'upstream-cidrs-help',
              }"
              :auto-size="{ minRows: 2 }"
              placeholder="10.40.20.0/24"
            />
            <template #extra>
              <span id="upstream-cidrs-help">{{
                t('upstreamForm.leaveBlankToAllowAnyEligibleNetworkTo')
              }}</span>
            </template>
          </FormItem>
          <FormItem :label="t('upstreamChanges.healthCheckPath')">
            <Input
              v-model.trim="draft.health_path"
              :input-attrs="{
                'aria-label': t('upstreamChanges.healthCheckPath'),
                'aria-describedby': 'upstream-health-help',
              }"
              placeholder="/"
            />
            <template #extra>
              <span id="upstream-health-help">{{
                t('upstreamForm.leaveBlankToTestTheServiceAddress')
              }}</span>
            </template>
          </FormItem>
          <FormItem :label="t('upstreamForm.circuitBreakerFailures')">
            <OptionalNumber
              v-model="draft.breaker_failures"
              :min="1"
              :max="100"
              :label="t('upstreamForm.circuitBreakerFailures')"
              kind="failures"
            />
          </FormItem>
          <FormItem :label="t('upstreamForm.circuitBreakerCooldownMs')">
            <OptionalNumber
              v-model="draft.breaker_cooldown_ms"
              :min="1000"
              :max="300000"
              :label="t('upstreamForm.circuitBreakerCooldownMs')"
              kind="ms"
            />
          </FormItem>
        </div>
        <h3>{{ t('governance.title') }}</h3>
        <GovernanceFields
          v-model="draft.governance"
          upstream
        />
      </CollapseItem>
    </Collapse>
  </div>
</template>

<style scoped>
.upstream-form {
  container-type: inline-size;
  display: grid;
  gap: 24px;
}
.upstream-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 16px;
}
.upstream-fields > .full {
  grid-column: 1 / -1;
}
.metadata-help {
  margin: 0;
}
.upstream-fields :deep(.arco-form-item) {
  margin-bottom: 0;
}
.upstream-form h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 500;
}
.upstream-advanced h3 {
  margin-block: 24px 8px;
}
.upstream-advanced :deep(.arco-collapse-item-header) {
  border-radius: var(--border-radius-medium);
}
.upstream-advanced-open {
  transform: rotate(180deg);
}
.upstream-advanced :deep(.arco-collapse-item-content) {
  background: transparent;
}
.upstream-advanced :deep(.arco-collapse-item-content-box) {
  padding-block-start: 16px;
}
@container (max-width: 470px) {
  .upstream-fields {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
