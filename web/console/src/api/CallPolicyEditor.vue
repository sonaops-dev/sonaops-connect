<script setup lang="ts">
import { Select, Input } from '@arco-design/web-vue'
import type { CallPolicy } from '../../../shared/src/api'
import { t } from '../../../shared/src/locale'
const props = defineProps<{ streaming: boolean }>()
const policy = defineModel<CallPolicy>()
</script>
<template>
  <details>
    <summary>{{ t('callPolicy.title') }}</summary>
    <p>{{ t('callPolicy.help') }}</p>
    <label
      ><input
        type="checkbox"
        :checked="!!policy"
        @change="
          policy = ($event.target as HTMLInputElement).checked
            ? { public_semantics: 'write', upstream_semantics: 'write' }
            : undefined
        "
      />{{ t('governance.configure') }}</label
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
      <label
        ><input
          type="checkbox"
          :checked="!!policy.idempotency"
          @change="
            policy.idempotency = ($event.target as HTMLInputElement).checked
              ? { required: true, retention_seconds: 86400, result_path: '/api/v1/results/{key}' }
              : undefined
          "
        />{{ t('callPolicy.idempotency') }}</label
      >
      <template v-if="policy.idempotency">
        <label
          >{{ t('callPolicy.retention')
          }}<input
            :placeholder="t('forms.enterNumber')"
            v-model.number="policy.idempotency.retention_seconds"
            type="number"
            min="60"
            max="604800"
        /></label>
        <label
          >{{ t('callPolicy.result')
          }}<Input
            v-model="policy.idempotency.result_path"
            placeholder="/api/v1/results/{key}"
        /></label>
      </template>
      <label v-if="!streaming"
        ><input
          type="checkbox"
          :checked="!!policy.retry"
          @change="
            policy.retry = ($event.target as HTMLInputElement).checked
              ? { max_attempts: 2, backoff_ms: 100, budget_ms: 1000 }
              : undefined
          "
        />{{ t('callPolicy.retry') }}</label
      >
      <template v-if="policy.retry && !streaming">
        <label
          >{{ t('callPolicy.attempts')
          }}<input
            :placeholder="t('forms.enterNumber')"
            v-model.number="policy.retry.max_attempts"
            type="number"
            min="2"
            max="3"
        /></label>
        <label
          >{{ t('callPolicy.backoff')
          }}<input
            :placeholder="t('forms.enterNumber')"
            v-model.number="policy.retry.backoff_ms"
            type="number"
            min="10"
            max="1000"
        /></label>
        <label
          >{{ t('callPolicy.budget')
          }}<input
            :placeholder="t('forms.enterNumber')"
            v-model.number="policy.retry.budget_ms"
            type="number"
            min="100"
            max="10000"
        /></label>
      </template>
    </div>
  </details>
</template>

<style scoped>
.select-field {
  display: grid;
  gap: 6px;
}
</style>
