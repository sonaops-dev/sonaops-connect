<script setup lang="ts">
import { Checkbox, Input, Select, Textarea } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import type { ConsumerVersion } from '../../../shared/src/api'

const version = defineModel<ConsumerVersion | undefined>()
const states = [
  ['active', 'apiVersion.active'],
  ['deprecated', 'apiVersion.deprecated'],
  ['retired', 'apiVersion.retired'],
] as const
const timestampFields = [
  ['deprecated_at', 'apiVersion.deprecatedAt'],
  ['sunset_at', 'apiVersion.sunsetAt'],
] as const

function toggle(enabled: boolean) {
  version.value = enabled ? { family_id: '', version: 'v1', state: 'active' } : undefined
}

function changeState(state: ConsumerVersion['state']) {
  if (!version.value) return
  version.value.state = state
  if (state === 'active') {
    delete version.value.deprecated_at
    delete version.value.sunset_at
    delete version.value.replacement_version
    delete version.value.migration_guide
  }
  if (state !== 'retired') delete version.value.drain_evidence
}

function localDate(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

function updateDate(field: (typeof timestampFields)[number][0], event: Event) {
  if (!version.value) return
  const input = event.target as HTMLInputElement
  const date = new Date(input.value)
  if (input.value && Number.isFinite(date.getTime())) version.value[field] = date.toISOString()
  else delete version.value[field]
}
</script>

<template>
  <fieldset class="form-grid">
    <legend>{{ t('apiVersion.title') }}</legend>
    <Checkbox
      :model-value="!!version"
      @change="(enabled) => toggle(enabled === true)"
    >
      {{ t('apiVersion.enable') }}
    </Checkbox>
    <template v-if="version">
      <label
        >{{ t('apiVersion.family')
        }}<Input
          v-model.trim="version.family_id"
          :max-length="65"
      /></label>
      <label
        >{{ t('apiVersion.version')
        }}<Input
          v-model.trim="version.version"
          :max-length="32"
      /></label>
      <Select
        :model-value="version.state"
        :aria-label="t('common.status')"
        :options="states.map(([value, label]) => ({ value, label: t(label) }))"
        @change="(value) => changeState(value as ConsumerVersion['state'])"
      />
      <template v-if="version.state !== 'active'">
        <label
          v-for="[field, label] in timestampFields"
          :key="field"
        >
          {{ t(label) }}
          <input
            :value="localDate(version[field])"
            type="datetime-local"
            @change="updateDate(field, $event)"
          />
        </label>
        <label
          >{{ t('apiVersion.replacement') }}<Input v-model.trim="version.replacement_version"
        /></label>
        <label
          >{{ t('apiVersion.guide')
          }}<Textarea
            v-model="version.migration_guide"
            :max-length="4000"
        /></label>
        <label v-if="version.state === 'retired'">
          {{ t('apiVersion.drain')
          }}<Textarea
            v-model="version.drain_evidence"
            :max-length="1000"
          />
        </label>
      </template>
    </template>
  </fieldset>
</template>
