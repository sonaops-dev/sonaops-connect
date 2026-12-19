<script setup lang="ts">
import { Switch, DatePicker, Input, Select, Textarea } from '@arco-design/web-vue'
import { nextTick, ref } from 'vue'
import { t } from '../../../shared/src/locale'
import type { ConsumerVersion } from '../../../shared/src/api'
import Modal from '../../../shared/src/Modal.vue'

const version = defineModel<ConsumerVersion | undefined>()
const pending = ref<{ kind: 'disable' } | { kind: 'state'; state: ConsumerVersion['state'] }>()
const stateSelect = ref<HTMLElement>()
function focusState() {
  void nextTick(() => {
    requestAnimationFrame(() => {
      if (
        !pending.value &&
        (document.activeElement === document.body ||
          stateSelect.value?.contains(document.activeElement))
      )
        stateSelect.value?.querySelector('input')?.focus({ preventScroll: true })
    })
  })
}
const states = [
  ['active', 'apiVersion.active'],
  ['deprecated', 'apiVersion.deprecated'],
  ['retired', 'apiVersion.retired'],
] as const
const timestampFields = [
  ['deprecated_at', 'apiVersion.deprecatedAt'],
  ['sunset_at', 'apiVersion.sunsetAt'],
] as const

function applyToggle(enabled: boolean) {
  version.value = enabled ? { family_id: '', version: 'v1', state: 'active' } : undefined
}

function toggle(enabled: boolean) {
  if (
    !enabled &&
    version.value &&
    (version.value.family_id ||
      version.value.version !== 'v1' ||
      version.value.state !== 'active' ||
      version.value.deprecated_at ||
      version.value.sunset_at ||
      version.value.replacement_version ||
      version.value.migration_guide ||
      version.value.drain_evidence)
  ) {
    pending.value = { kind: 'disable' }
    return
  }
  applyToggle(enabled)
}

function applyState(state: ConsumerVersion['state']) {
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

function changeState(state: ConsumerVersion['state']) {
  const current = version.value
  if (!current || state === current.state) return
  if (
    (state === 'active' &&
      (current.deprecated_at ||
        current.sunset_at ||
        current.replacement_version ||
        current.migration_guide ||
        current.drain_evidence)) ||
    (state !== 'retired' && current.drain_evidence)
  ) {
    pending.value = { kind: 'state', state }
    return
  }
  applyState(state)
  focusState()
}

function cancelChange() {
  const change = pending.value
  pending.value = undefined
  if (change?.kind === 'state') focusState()
}

function confirmChange() {
  const change = pending.value
  pending.value = undefined
  if (change?.kind === 'disable') applyToggle(false)
  else if (change?.kind === 'state') {
    applyState(change.state)
    focusState()
  }
}

function updateDate(
  field: (typeof timestampFields)[number][0],
  value: string | number | Date | undefined,
) {
  if (!version.value) return
  const date = value != null ? new Date(value) : undefined
  if (date && Number.isFinite(date.getTime())) version.value[field] = date.toISOString()
  else delete version.value[field]
}
</script>

<template>
  <div class="form-grid option-fields">
    <label class="full option-toggle">
      <span>{{ t('apiVersion.enable') }}</span>
      <Switch
        :aria-label="t('apiVersion.enable')"
        :model-value="!!version"
        @change="toggle($event === true)"
      />
    </label>
    <template v-if="version">
      <label
        >{{ t('apiVersion.family')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('apiVersion.family') })"
          v-model.trim="version.family_id"
          :max-length="65"
      /></label>
      <label
        >{{ t('apiVersion.version')
        }}<Input
          :placeholder="t('forms.enterValue', { field: t('apiVersion.version') })"
          v-model.trim="version.version"
          :max-length="32"
      /></label>
      <div
        ref="stateSelect"
        class="control-field"
      >
        <div>{{ t('common.status') }}</div>
        <Select
          :model-value="version.state"
          :aria-label="t('common.status')"
          :options="states.map(([value, label]) => ({ value, label: t(label) }))"
          @change="(value) => changeState(value as ConsumerVersion['state'])"
        />
      </div>
      <template v-if="version.state !== 'active'">
        <div
          class="control-field"
          v-for="[field, label] in timestampFields"
          :key="field"
        >
          {{ t(label) }}
          <DatePicker
            :aria-label="t(label)"
            :model-value="version[field] ? new Date(version[field]!) : undefined"
            :placeholder="t(label)"
            show-time
            allow-clear
            format="YYYY-MM-DD HH:mm"
            value-format="timestamp"
            @change="updateDate(field, $event)"
          />
        </div>
        <label
          >{{ t('apiVersion.replacement')
          }}<Input
            :placeholder="t('forms.enterValue', { field: t('apiVersion.replacement') })"
            v-model.trim="version.replacement_version"
        /></label>
        <label
          >{{ t('apiVersion.guide')
          }}<Textarea
            :placeholder="t('forms.enterValue', { field: t('apiVersion.guide') })"
            v-model="version.migration_guide"
            :max-length="4000"
        /></label>
        <label v-if="version.state === 'retired'">
          {{ t('apiVersion.drain')
          }}<Textarea
            :placeholder="t('forms.enterValue', { field: t('apiVersion.drain') })"
            v-model="version.drain_evidence"
            :max-length="1000"
          />
        </label>
      </template>
    </template>
  </div>
  <Modal
    v-if="pending"
    :title="t('apiVersion.discardTitle')"
    :submit="t('apiVersion.discardConfirm')"
    :busy="false"
    @close="cancelChange"
    @submit="confirmChange"
  >
    <p>
      {{ t(pending.kind === 'disable' ? 'apiVersion.disableWarning' : 'apiVersion.stateWarning') }}
    </p>
  </Modal>
</template>
