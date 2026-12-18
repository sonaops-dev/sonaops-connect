<script setup lang="ts">
import LimitField from '../../../shared/src/LimitField.vue'
import { Checkbox, InputNumber, Select, Input } from '@arco-design/web-vue'
import type { CallPolicy } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
const props = defineProps<{ streaming: boolean }>()
const policy = defineModel<CallPolicy>()
</script>
<template>
  <section class="call-policy">
    <h3>{{ t('callPolicy.title') }}</h3>
    <p>{{ t('callPolicy.help') }}</p>
    <Checkbox
      :model-value="!!policy"
      @update:model-value="
        policy =
          $event === true ? { public_semantics: 'write', upstream_semantics: 'write' } : undefined
      "
      >{{ t('governance.configure') }}</Checkbox
    >
    <div
      v-if="policy"
      class="form-grid"
    >
      <div class="select-field">
        <span>{{ t('callPolicy.public') }}</span
        ><Select
          v-model="policy.public_semantics"
          :options="['safe', 'idempotent', 'write']"
        />
      </div>
      <div class="select-field">
        <span>{{ t('callPolicy.upstream') }}</span
        ><Select
          v-model="policy.upstream_semantics"
          :options="['safe', 'idempotent', 'write']"
        />
      </div>
      <Checkbox
        class="full"
        :model-value="!!policy.idempotency"
        @update:model-value="
          policy.idempotency =
            $event === true
              ? { required: true, retention_seconds: 86400, result_path: '/api/v1/results/{key}' }
              : undefined
        "
        >{{ t('callPolicy.idempotency') }}</Checkbox
      >
      <template v-if="policy.idempotency">
        <LimitField
          v-model="policy.idempotency.retention_seconds"
          kind="seconds"
          :label="t('callPolicy.retention')"
          :min="60"
          :max="604800"
        />
        <label
          >{{ t('callPolicy.result')
          }}<Input
            v-model="policy.idempotency.result_path"
            placeholder="/api/v1/results/{key}"
        /></label>
      </template>
      <Checkbox
        class="full"
        v-if="!streaming"
        :model-value="!!policy.retry"
        @update:model-value="
          policy.retry =
            $event === true ? { max_attempts: 2, backoff_ms: 100, budget_ms: 1000 } : undefined
        "
        >{{ t('callPolicy.retry') }}</Checkbox
      >
      <template v-if="policy.retry && !streaming">
        <label
          >{{ t('callPolicy.attempts')
          }}<InputNumber
            :placeholder="t('forms.enterNumber')"
            v-model="policy.retry.max_attempts"
            :precision="0"
            :min="2"
            :max="3"
        /></label>
        <LimitField
          v-model="policy.retry.backoff_ms"
          kind="time"
          :label="t('callPolicy.backoff')"
          :min="10"
          :max="1000"
        />
        <LimitField
          v-model="policy.retry.budget_ms"
          kind="time"
          :label="t('callPolicy.budget')"
          :min="100"
          :max="10000"
        />
      </template>
    </div>
  </section>
</template>

<style scoped>
.call-policy {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.call-policy :is(p, h3) {
  margin: 0;
}
.call-policy .form-grid {
  width: 100%;
}
.select-field {
  display: grid;
  gap: 6px;
}
</style>
