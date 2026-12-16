<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { Button, Card, Collapse, CollapseItem, Spin, Tag, Textarea } from '@arco-design/web-vue'
import CandidateReview from '../api/CandidateReview.vue'
import type { ReviewablePlan } from '../../../shared/src/api'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import type { EffectiveGovernance } from '../../../shared/src/api'
import APISelection from '../../../shared/src/APISelection.vue'
import type { APIRoute } from '../../../shared/src/api'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { message, timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Deployment, Version } from '../consoleAPI'
const {
  data: versions,
  busy,
  error,
  refresh,
} = usePageData(() => admin.list<Version>('versions'), [])
const { busy: saving, error: actionError, run } = useAction()
const viewing = ref<Version>()
const deploymentLabels: Record<
  Deployment['status'],
  | 'deployment.submitted'
  | 'deployment.deploying'
  | 'deployment.effective'
  | 'deployment.partiallyFailed'
> = {
  submitted: 'deployment.submitted',
  deploying: 'deployment.deploying',
  effective: 'deployment.effective',
  partially_failed: 'deployment.partiallyFailed',
}
let polling: ReturnType<typeof setInterval> | undefined
let pollingRequest = false
let disposed = false
const pollingError = ref('')
onMounted(() => {
  polling = setInterval(async () => {
    if (
      pollingRequest ||
      busy.value ||
      saving.value ||
      !versions.value.some((v) => v.active && v.deployment.status !== 'effective')
    )
      return
    pollingRequest = true
    try {
      const latest = await admin.list<Version>('versions')
      if (!disposed && !busy.value) {
        versions.value = latest
        pollingError.value = ''
      }
    } catch (err) {
      if (!disposed) pollingError.value = message(err)
    } finally {
      pollingRequest = false
    }
  }, 3000)
})
onBeforeUnmount(() => {
  disposed = true
  clearInterval(polling)
})
const record = ref<{ id?: number; note: string }>()
const candidateReview = ref<{ hasWork: () => boolean; isBusy: () => boolean }>()
type RouteChange = {
  id: string
  name: string
  method: string
  path: string
  fields?: string[]
  exposed_fields?: string[]
  warnings?: string[]
}
interface ReleaseDiff extends ReviewablePlan {
  effective_governance: Record<string, EffectiveGovernance>
  active_version: number
  version_id?: number
  added: RouteChange[]
  changed: RouteChange[]
  removed: RouteChange[]
  validation_error?: string
}
const diff = ref<ReleaseDiff>()
const reviewRevision = ref<string>()
const apis = ref<APIRoute[]>([])
const selected = ref<string[]>([])
function reviewBusy() {
  return saving.value || !!candidateReview.value?.isBusy()
}
function hasWork() {
  return (
    !!record.value &&
    (!!record.value.note.trim() ||
      !!selected.value.length ||
      !!reviewRevision.value ||
      !!candidateReview.value?.hasWork())
  )
}
function canLeave() {
  return !reviewBusy() && (!hasWork() || window.confirm(t('draftGuard.release')))
}
defineExpose({ canLeave })
function closeRelease() {
  if (canLeave()) record.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (reviewBusy() || hasWork()) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function changeSelection() {
  if (reviewBusy()) return
  if (candidateReview.value?.hasWork() && !window.confirm(t('versions.discardReview'))) return
  diff.value = undefined
  reviewRevision.value = undefined
}
watch(selected, () => {
  if (!record.value?.id) diff.value = undefined
})
function previewSelected() {
  return run(async () => {
    reviewRevision.value = undefined
    diff.value = await admin.send('publish/plan', 'POST', { api_ids: selected.value })
  })
}
function openRelease(id?: number) {
  diff.value = undefined
  reviewRevision.value = undefined
  selected.value = []
  record.value = { id, note: '' }
  return run(async () => {
    if (id) diff.value = await admin.send('versions/' + id + '/plan', 'POST', {})
    else {
      apis.value = await admin.list<APIRoute>('apis')
    }
  })
}
function save() {
  const entry = record.value
  if (!entry || !diff.value || diff.value.validation_error || !reviewRevision.value) return
  return run(async () => {
    await admin.send('change-sets/' + diff.value!.id + '/publish', 'POST', {
      revision: reviewRevision.value,
      note: entry.note,
    })
    record.value = undefined
    void refresh()
  }, t('deployment.submitted'))
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :load-error="error"
    :error="pollingError"
    :reload="refresh"
  >
    <template #actions>
      <Button
        type="primary"
        @click="openRelease()"
        >{{ t('console.publishRelease') }}</Button
      >
    </template>
    <Card
      :title="t('versions.releaseHistory')"
      :body-style="{ padding: 0 }"
    >
      <div class="table-wrap">
        <DataTable
          v-if="versions.length"
          :rows="versions"
          :columns="[
            t('apIs.release'),
            t('versions.timeNotes'),
            t('versions.publishedBy'),
            t('versions.routes'),
            t('console.upstreams'),
            t('common.status'),
            t('deployment.status'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>#{{ r.id }}</strong></template
            >
            <template v-if="column === 1"
              >{{ timestamp(r.created_at) }}<small>{{ r.note || '—' }}</small></template
            >
            <template v-if="column === 2">{{ r.actor }}</template>
            <template v-if="column === 3">{{ r.route_count }}</template>
            <template v-if="column === 4">{{ r.upstream_count }}</template>
            <template v-if="column === 5"
              ><Tag :color="r.active ? 'green' : undefined">{{
                r.active ? t('versions.activeRelease') : t('upstreamRelease.previousRelease')
              }}</Tag></template
            >
            <template v-if="column === 6">
              <Tag
                :color="
                  r.deployment.status === 'effective'
                    ? 'green'
                    : r.deployment.status === 'partially_failed'
                      ? 'red'
                      : 'orange'
                "
                >{{ t(deploymentLabels[r.deployment.status]) }}</Tag
              >
            </template>
            <template v-if="column === 7"
              ><Button
                type="text"
                @click="viewing = r"
                >{{ t('deployment.viewInstances') }}</Button
              >
              <Button
                v-if="!r.active"
                type="text"
                @click="openRelease(r.id)"
                >{{ t('versions.rollBackToThisRelease') }}</Button
              ></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else-if="!error"
          :title="t('versions.noReleasesYet')"
          :detail="t('versions.publishAnUpstreamOrPublishTheEnabledApi')"
        />
      </div>
    </Card>
    <template #dialogs>
      <Modal
        v-if="viewing"
        :busy="false"
        :title="t('deployment.instances')"
        @close="viewing = undefined"
      >
        <p>{{ t('deployment.details') }}</p>
        <p v-if="!versions.find((v) => v.id === viewing?.id)?.deployment.instances.length">
          {{ t('deployment.noTargets') }}
        </p>
        <ul>
          <li
            v-for="instance in versions.find((v) => v.id === viewing?.id)?.deployment.instances"
            :key="instance.id"
          >
            <code>{{ instance.id }}</code>
            <p>
              {{ t('deployment.generation') }} {{ instance.loaded_generation }} /
              {{ instance.required_generation }}
            </p>
            <p>
              {{ instance.ready ? t('deployment.ready') : t('deployment.notReady') }} ·
              {{ t('deployment.lastSeen') }} {{ timestamp(instance.last_seen) }}
            </p>
            <p>{{ t('deployment.deadline') }} {{ timestamp(instance.deadline) }}</p>
            <p>
              {{ t('deployment.loadedDigest') }} <code>{{ instance.snapshot_digest || '—' }}</code>
            </p>
            <p>
              {{ t('deployment.expectedDigest') }}
              <code>{{ instance.expected_digest || '—' }}</code>
            </p>
            <p
              v-if="instance.error"
              class="error-notice"
            >
              {{ instance.error }}
            </p>
          </li>
        </ul>
      </Modal>
      <Modal
        v-if="record"
        :title="
          record.id ? t('versions.rollbackTo', { id: record.id }) : t('versions.publishARelease')
        "
        :submit="
          diff && !diff.validation_error && reviewRevision
            ? record.id
              ? t('upstreamRelease.confirmRollback')
              : t('console.publishRelease')
            : undefined
        "
        :busy="reviewBusy()"
        :error="actionError || diff?.validation_error"
        wide
        @close="closeRelease"
        @submit="save"
      >
        <p class="muted">
          {{
            record.id
              ? t('versions.restoreThisReleaseSRoutesAndUpstreamsCurrent')
              : t('workspace.selectedOnly')
          }}
        </p>
        <template v-if="!record.id">
          <APISelection
            v-if="!diff"
            v-model="selected"
            :apis="apis"
            :legend="t('workspace.publishSelected')"
            :empty="t('apIs.noApisConfigured')"
          />
          <p v-if="diff">{{ t('versions.selectionLocked') }}</p>
          <Button
            v-if="diff"
            :disabled="reviewBusy()"
            @click="changeSelection"
            >{{ t('versions.changeSelection') }}</Button
          >
          <Button
            v-if="!diff"
            :disabled="!selected.length"
            :loading="saving"
            @click="previewSelected"
            >{{ t('workspace.preview') }}</Button
          >
          <p v-if="diff">{{ t('workspace.selectionChange') }}</p>
        </template>
        <div
          v-if="saving && !diff"
          class="diff-loading"
          role="status"
        >
          <Spin /> {{ t('versions.loadingReleaseChanges') }}
        </div>
        <template v-if="diff">
          <p>
            {{
              diff.active_version
                ? t('versions.compareToActive', { id: diff.active_version })
                : t('versions.compareToEmpty')
            }}
          </p>
          <Collapse :default-active-key="['added', 'changed', 'removed']">
            <CollapseItem
              v-for="(rows, label) in {
                added: diff.added,
                changed: diff.changed,
                removed: diff.removed,
              }"
              :key="label"
              :header="`${t(label === 'added' ? 'versions.added' : label === 'changed' ? 'versions.changed' : 'versions.removed')} · ${rows.length}`"
              class="diff-group"
            >
              <p
                v-if="!rows.length"
                class="muted"
              >
                {{ t('versions.none') }}
              </p>
              <ul v-else>
                <li
                  v-for="row in rows"
                  :key="row.id"
                >
                  <strong>{{ row.name }}</strong>
                  <code>{{ row.method }} {{ row.path }}</code>
                  <small v-if="row.fields?.length">{{ row.fields.join(', ') }}</small>
                  <p
                    v-for="warning in row.warnings"
                    :key="warning"
                  >
                    {{ warning }}
                  </p>
                  <div
                    v-if="row.exposed_fields?.length"
                    class="action-row"
                  >
                    <Tag color="orange">{{ t('versions.newPublicResponseFields') }}</Tag>
                    <code
                      v-for="field in row.exposed_fields"
                      :key="field"
                      >{{ field }}</code
                    >
                  </div>
                </li>
              </ul>
            </CollapseItem>
          </Collapse>
        </template>
        <CandidateReview
          v-if="diff"
          ref="candidateReview"
          :key="diff.id"
          v-model="reviewRevision"
          :plan="diff"
        />
        <EffectiveGovernanceView
          v-if="diff"
          :policies="diff.effective_governance"
          :names="
            Object.fromEntries(
              [...diff.added, ...diff.changed, ...diff.removed].map((api) => [api.id, api.name]),
            )
          "
        />
        <label
          >{{ t('common.notes')
          }}<Textarea
            v-model="record.note"
            :placeholder="t('apiBundles.releaseNoteExample')"
            :auto-size="{ minRows: 3 }"
            :max-length="500"
            :textarea-attrs="{ 'aria-label': t('common.notes') }"
        /></label>
      </Modal>
    </template>
  </PageView>
</template>

<style scoped>
.diff-loading {
  display: flex;
  align-items: center;
  gap: 8px;
}
.diff-group ul {
  list-style: none;
}
.diff-group li {
  display: grid;
  gap: 4px;
  padding-block: 6px;
}
</style>
