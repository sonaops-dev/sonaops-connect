<script setup lang="ts">
import { t } from '../../shared/src/locale'
import { Input, Textarea, Collapse, CollapseItem } from '@arco-design/web-vue'
import GovernanceEditor from '../../shared/src/GovernanceEditor.vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
import BackendAuthEditor from './BackendAuthEditor.vue'
import type { AuthProfile, UpstreamInput } from './consoleAPI'

defineProps<{ draft: UpstreamInput; editing?: boolean; profiles?: AuthProfile[] }>()
const networks = defineModel<string>('networks', { required: true })
</script>

<template>
  <div class="form-grid">
    <label class="full"
      >{{ t('upstreamForm.upstreamName')
      }}<Input
        v-model.trim="draft.name"
        :placeholder="t('upstreamForm.nameExample')"
        :input-attrs="{ required: true }"
        :max-length="120"
    /></label>
    <label class="full"
      >{{ t('upstreamForm.upstreamIdentifier') }}
      <Input
        v-model.trim="draft.identifier"
        :readonly="editing"
        :max-length="63"
        :input-attrs="{ pattern: '[a-z](?:[a-z0-9]|-)*' }"
        placeholder="orders-service"
      />
      <small>{{ t('upstreamForm.useTheSameIdentifierInEachDeploymentTo') }}</small>
    </label>
    <div class="full">
      <label>
        {{ t('upstreamForm.serviceAddress') }}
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
      </label>
      <small
        id="upstream-address-help"
        class="muted"
        >{{ t('upstreamForm.useHttpOrHttpsWithAnOptionalPort') }}</small
      >
    </div>
    <label class="full"
      >{{ t('upstreamForm.optionalDescription')
      }}<Textarea
        v-model.trim="draft.description"
        :placeholder="t('upstreamForm.descriptionExample')"
        :max-length="4000"
        :textarea-attrs="{ 'aria-label': t('common.description') }"
        :auto-size="{ minRows: 2 }"
    /></label>
  </div>
  <BackendAuthEditor
    :draft="draft"
    :profiles="profiles ?? []"
  />
  <Collapse class="advanced-settings"
    ><CollapseItem
      :header="t('routeForm.advancedSettings')"
      key="advanced"
    >
      <div class="form-grid">
        <label class="full">
          {{ t('upstreamChanges.allowedCidrs') }}
          <Textarea
            v-model="networks"
            :textarea-attrs="{ 'aria-label': t('upstreamChanges.allowedCidrs') }"
            :auto-size="{ minRows: 2 }"
            placeholder="10.40.20.0/24"
          />
          <small>{{ t('upstreamForm.leaveBlankToAllowAnyEligibleNetworkTo') }}</small>
        </label>
        <label
          >{{ t('routeForm.requestTimeoutMs')
          }}<OptionalNumber
            v-model="draft.timeout_ms"
            :min="100"
            :max="10000"
        /></label>
        <label>
          {{ t('upstreamChanges.healthCheckPath') }}
          <Input
            v-model.trim="draft.health_path"
            :input-attrs="{ 'aria-label': t('upstreamChanges.healthCheckPath') }"
            placeholder="/"
          />
          <small>{{ t('upstreamForm.leaveBlankToTestTheServiceAddress') }}</small>
        </label>
        <label
          >{{ t('upstreamForm.circuitBreakerFailures')
          }}<OptionalNumber
            v-model="draft.breaker_failures"
            :min="1"
            :max="100"
        /></label>
        <label
          >{{ t('upstreamForm.circuitBreakerCooldownMs')
          }}<OptionalNumber
            v-model="draft.breaker_cooldown_ms"
            :min="1000"
            :max="300000"
        /></label>
      </div>
      <GovernanceEditor v-model="draft.governance" /> </CollapseItem
  ></Collapse>
</template>
