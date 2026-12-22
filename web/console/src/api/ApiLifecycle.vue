<script setup lang="ts">
import { Button, DatePicker, Doption, Dropdown, Select, Textarea } from '@arco-design/web-vue'
import { ref } from 'vue'
import Modal from '../../../shared/src/Modal.vue'
import { t } from '../../../shared/src/locale'
import type { ConsumerVersion } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { managementRequest } from '../managementAPI'
import { useConsoleAccess } from '../access'
import { admin } from '../consoleAPI'

const props = defineProps<{
  api: string
  version: ConsumerVersion
  enabled: boolean
  blocked: boolean
}>()
const emit = defineEmits<{ toggle: []; saved: [] }>()
const action = ref<'deprecated' | 'retired'>()
const sunset = ref('')
const guide = ref('')
const replacement = ref<string>()
const drain = ref('')
const replacements = ref<{ label: string; value: string }[]>([])
const loaded = ref(false)
const retirementBlocked = ref<boolean>()
const migration = ref<{ source: number; replacement?: number }>()
const access = useConsoleAccess()
const { busy, error, run } = useAction()

function open(next: NonNullable<typeof action.value>) {
  action.value = next
  error.value = ''
  drain.value = ''
  loaded.value = false
  retirementBlocked.value = undefined
  migration.value = undefined
  return run(async () => {
    const result = await managementRequest('get', '/apis/{id}/lifecycle', {
      path: { id: props.api },
    })
    if (next === 'retired') {
      retirementBlocked.value = result.retirement_blocked ?? undefined
      loaded.value = true
      if (access.can('logs:read', 'api', props.api) && access.can('applications:read')) {
        const now = Date.now()
        const query = new URLSearchParams({
          from: new Date(now - 7 * 86400000).toISOString(),
          to: new Date(now).toISOString(),
          limit: '1',
        })
        const report = await admin.get<{
          trend: { source: number; replacement: number }[]
          replacement_version?: string
        }>(`apis/${props.api}/migration-impact?${query}`)
        migration.value = {
          source: report.trend.reduce((count, bucket) => count + bucket.source, 0),
          replacement: report.replacement_version
            ? report.trend.reduce((count, bucket) => count + bucket.replacement, 0)
            : undefined,
        }
      }
      return
    }
    sunset.value = result.version.sunset_at ?? ''
    guide.value = result.version.migration_guide ?? ''
    replacements.value = result.replacements.map((entry) => ({
      label: [entry.version, entry.method, entry.path].join(' '),
      value: entry.id,
    }))
    replacement.value = result.replacements.find(
      (entry) => entry.version === result.version.replacement_version,
    )?.id
    loaded.value = true
  })
}

function setSunset(value: string | number | Date | undefined) {
  const date = value == null ? undefined : new Date(value)
  sunset.value = date && Number.isFinite(date.getTime()) ? date.toISOString() : ''
}

function submit() {
  const state = action.value
  if (!state || !loaded.value || props.blocked || retirementBlocked.value) return
  const body =
    state === 'retired'
      ? { state, drain_evidence: drain.value.trim() }
      : {
          state,
          sunset_at: sunset.value,
          migration_guide: guide.value.trim(),
          replacement_api_id: replacement.value,
        }
  return run(async () => {
    await managementRequest('patch', '/apis/{id}/lifecycle', { path: { id: props.api }, body })
    action.value = undefined
    emit('saved')
  })
}
</script>

<template>
  <Dropdown
    v-if="version.state !== 'retired'"
    trigger="click"
    position="br"
  >
    <Button :disabled="blocked">{{ t('apiVersion.lifecycle') }}</Button>
    <template #content>
      <Doption @click="emit('toggle')">{{
        t(enabled ? 'enableDialog.disable' : 'enableDialog.enable')
      }}</Doption>
      <Doption @click="open('deprecated')">{{
        t(version.state === 'deprecated' ? 'apiVersion.editDeprecation' : 'apiVersion.deprecate')
      }}</Doption>
      <Doption
        v-if="version.state === 'deprecated'"
        @click="open('retired')"
        >{{ t('apiVersion.retire') }}</Doption
      >
    </template>
  </Dropdown>
  <Modal
    v-if="action"
    :title="
      t(
        action === 'retired'
          ? 'apiVersion.retire'
          : version.state === 'deprecated'
            ? 'apiVersion.editDeprecation'
            : 'apiVersion.deprecate',
      )
    "
    :busy="busy"
    :error="error"
    :danger="action === 'retired'"
    :submit="t(action === 'retired' ? 'apiVersion.retire' : 'common.save')"
    :submit-disabled="
      blocked ||
      !loaded ||
      (action === 'retired' ? retirementBlocked || !drain.trim() : !sunset || !guide.trim())
    "
    @close="action = undefined"
    @submit="submit"
  >
    <template v-if="action === 'retired'">
      <p>{{ t('apiVersion.retireHelp', { version: version.version }) }}</p>
      <p v-if="retirementBlocked !== undefined">
        {{ t(retirementBlocked ? 'apiVersion.grantsRemain' : 'apiVersion.noGrantsRemain') }}
      </p>
      <p v-if="migration">
        {{ t('apiVersion.recentCalls', { count: migration.source }) }}
        <template v-if="migration.replacement !== undefined">
          · {{ t('apiVersion.replacementCalls', { count: migration.replacement }) }}
        </template>
      </p>
      <label>
        {{ t('apiVersion.drain') }}
        <Textarea
          v-model="drain"
          :max-length="1000"
          :auto-size="{ minRows: 3, maxRows: 6 }"
          :disabled="busy"
        />
      </label>
    </template>
    <template v-else-if="loaded">
      <p>{{ t('apiVersion.deprecateHelp') }}</p>
      <div class="select-field">
        <span>{{ t('apiVersion.sunsetAt') }}</span>
        <DatePicker
          :model-value="sunset ? new Date(sunset) : undefined"
          :aria-label="t('apiVersion.sunsetAt')"
          show-time
          value-format="timestamp"
          :disabled="busy"
          @change="setSunset"
        />
      </div>
      <div
        v-if="replacements.length || version.state === 'deprecated'"
        class="select-field"
      >
        <span>{{ t('apiVersion.replacement') }}</span>
        <Select
          v-model="replacement"
          :aria-label="t('apiVersion.replacement')"
          :options="[{ label: t('apiVersion.noReplacement'), value: '' }, ...replacements]"
          :disabled="busy"
        />
      </div>
      <label>
        {{ t('apiVersion.guide') }}
        <Textarea
          v-model="guide"
          :max-length="4000"
          :auto-size="{ minRows: 3, maxRows: 8 }"
          :disabled="busy"
        />
      </label>
    </template>
  </Modal>
</template>
