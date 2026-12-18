<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { computed, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import {
  Alert,
  Button,
  Dropdown,
  Doption,
  Collapse,
  CollapseItem,
  Spin,
  Badge,
  Tag,
  Textarea,
} from '@arco-design/web-vue'
import { IconMore, IconStorage } from '@arco-design/web-vue/es/icon'
import { useConsoleAccess } from '../access'
import CandidateReview from '../api/CandidateReview.vue'
import MockRecovery from '../api/MockRecovery.vue'
import type { ReviewablePlan } from '../../../shared/src/api'
import EffectiveGovernanceView from '../api/EffectiveGovernance.vue'
import type { EffectiveGovernance } from '../../../shared/src/api'
import APISelection from '../../../shared/src/APISelection.vue'
import type { APIRoute } from '../../../shared/src/api'
import ListToolbar from '../../../shared/src/ListToolbar.vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { timestamp } from '../../../shared/src/api'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Deployment, Version } from '../consoleAPI'
const access = useConsoleAccess()
const publishers = ref(new Map<string, string>())
onMounted(async () => {
  if (!access.isAdmin()) return
  try {
    const accounts = await admin.list<{ id: string; email: string }>('operator-accounts')
    publishers.value = new Map(accounts.map((account) => [account.id, account.email]))
  } catch {
    // Release history remains usable when the account directory is unavailable.
  }
})
function publisher(actor: string) {
  return publishers.value.get(actor) || t('versions.publisherUnknown')
}
const {
  data: versions,
  busy,
  error,
  refresh,
  refreshInBackground,
  status,
} = usePageData(() => admin.list<Version>('versions'), [])
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const viewingId = ref<number>()
const viewing = computed(() => versions.value.find((version) => version.id === viewingId.value))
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
const deploymentBadge: Record<
  Deployment['status'],
  'normal' | 'processing' | 'success' | 'danger'
> = {
  submitted: 'normal',
  deploying: 'processing',
  effective: 'success',
  partially_failed: 'danger',
}
let polling: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  polling = setInterval(() => {
    if (
      saving.value ||
      record.value ||
      candidateReview.value?.isBusy() ||
      !versions.value.some((v) => v.active && v.deployment.status !== 'effective')
    )
      return
    void refreshInBackground()
  }, 3000)
})
onBeforeUnmount(() => {
  clearInterval(polling)
})
const record = ref<{ id?: number; note: string }>()
const candidateReview = ref<{
  hasWork: () => boolean
  isBusy: () => boolean
  getMock: () => { url: string; token: string; method: string; expires_at: string } | undefined
  clearMock: () => void
}>()
const recoveryMock = ref<{ url: string; token: string; method: string; expires_at: string }>()
function closeRecoveryMock() {
  candidateReview.value?.clearMock()
  recoveryMock.value = undefined
}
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
const reviewChanged = computed(
  () =>
    !!diff.value && (versions.value.find((v) => v.active)?.id ?? 0) !== diff.value.active_version,
)
const blocked = computed(() => status.value !== 'ready' || reviewChanged.value)
const showDialogs = computed(
  () =>
    status.value !== 'unauthenticated' &&
    status.value !== 'forbidden' &&
    status.value !== 'initial-loading' &&
    status.value !== 'initial-error',
)
watch(
  status,
  (value) => {
    if (value === 'unauthenticated' || value === 'forbidden') {
      viewingId.value = undefined
      recoveryMock.value = candidateReview.value?.getMock()
    } else if (value === 'ready') recoveryMock.value = undefined
  },
  { flush: 'sync' },
)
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
  if (blocked.value) return
  return run(async () => {
    reviewRevision.value = undefined
    diff.value = await admin.send('publish/plan', 'POST', { api_ids: selected.value })
  })
}
function openRelease(id?: number) {
  if (status.value !== 'ready') return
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
  if (
    blocked.value ||
    !entry ||
    !diff.value ||
    diff.value.validation_error ||
    !reviewRevision.value
  )
    return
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
    layout="list"
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="status === 'initial-error' ? refresh : undefined"
  >
    <section class="panel list-surface">
      <ListToolbar
        :reload="refresh"
        :loading="busy"
      >
        <template #commands>
          <Button
            type="primary"
            :disabled="status !== 'ready'"
            @click="openRelease()"
            >{{ t('console.publishRelease') }}</Button
          >
        </template>
      </ListToolbar>
      <div class="table-wrap">
        <DataTable
          :action-column-width="160"
          :numeric-columns="[3, 4]"
          :column-widths="[180, 212, undefined, 110, 140, 180]"
          :column-min-widths="[undefined, undefined, 180]"
          v-if="versions.length"
          :rows="versions"
          :columns="[
            t('versions.number'),
            t('versions.publishedAt'),
            t('versions.publishedBy'),
            t('versions.routes'),
            t('console.upstreams'),
            t('deployment.status'),
            t('common.actions'),
          ]"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><Button
                type="text"
                @click="viewingId = r.id"
                >#{{ r.id }}</Button
              >
              <small
                style="margin-inline-start: 8px"
                v-if="r.active"
                >{{ t('versions.activeRelease') }}</small
              ></template
            >
            <template v-if="column === 1">{{ timestamp(r.created_at) }}</template>
            <template v-if="column === 2">{{ publisher(r.actor) }}</template>
            <template v-if="column === 3">{{ r.route_count }}</template>
            <template v-if="column === 4">{{ r.upstream_count }}</template>
            <template v-if="column === 5">
              <Badge
                :status="deploymentBadge[r.deployment.status]"
                :text="t(deploymentLabels[r.deployment.status])"
              />
            </template>
            <template v-if="column === 6"
              ><Button
                type="text"
                @click="viewingId = r.id"
                >{{ t('deployment.viewInstances') }}</Button
              >
              <Dropdown
                v-if="!r.active"
                trigger="click"
              >
                <Button
                  type="text"
                  :aria-label="t('versions.rollbackTo', { id: r.id })"
                  ><template #icon><IconMore /></template
                ></Button>
                <template #content
                  ><Doption
                    :disabled="status !== 'ready'"
                    @click="openRelease(r.id)"
                    >{{ t('versions.rollbackShort') }}</Doption
                  ></template
                >
              </Dropdown></template
            >
          </template>
        </DataTable>
        <EmptyState v-else />
      </div>
    </section>
    <template #dialogs>
      <MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
      />
      <Modal
        v-if="viewing"
        :busy="false"
        :title="t('deployment.instances')"
        wide
        @close="viewingId = undefined"
      >
        <section class="deployment-summary">
          <div class="deployment-heading">
            <strong>#{{ viewing.id }}</strong>
            <Badge
              :status="deploymentBadge[viewing.deployment.status]"
              :text="t(deploymentLabels[viewing.deployment.status])"
            />
          </div>
          <dl class="deployment-fields">
            <div>
              <dt>{{ t('versions.publishedBy') }}</dt>
              <dd>{{ publisher(viewing.actor) }}</dd>
            </div>
            <div>
              <dt>{{ t('versions.publishedAt') }}</dt>
              <dd>{{ timestamp(viewing.created_at) }}</dd>
            </div>
          </dl>
          <p
            v-if="viewing.note"
            class="deployment-note"
          >
            {{ viewing.note }}
          </p>
        </section>
        <ul
          v-if="viewing.deployment.instances.length"
          class="deployment-instances"
        >
          <li
            v-for="instance in viewing.deployment.instances"
            :key="instance.id"
          >
            <div class="deployment-heading">
              <div class="deployment-instance-id">
                <IconStorage aria-hidden="true" />
                <code>{{ instance.id }}</code>
              </div>
              <Tag :color="instance.ready ? 'green' : 'orange'">
                {{ t(instance.ready ? 'deployment.ready' : 'deployment.notReady') }}
              </Tag>
            </div>
            <dl class="deployment-fields">
              <div>
                <dt>{{ t('deployment.generation') }}</dt>
                <dd class="deployment-generation">
                  {{ instance.loaded_generation }} / {{ instance.required_generation }}
                </dd>
              </div>
              <div>
                <dt>{{ t('deployment.lastSeen') }}</dt>
                <dd>{{ timestamp(instance.last_seen) }}</dd>
              </div>
            </dl>
            <p
              v-if="instance.error"
              class="error-notice"
            >
              {{ instance.error }}
            </p>
          </li>
        </ul>
        <EmptyState
          v-else
          :description="t('deployment.noTargets')"
        />
      </Modal>
      <Modal
        v-if="record"
        :visible="showDialogs"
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
        :submit-disabled="blocked"
        :error="actionError || diff?.validation_error"
        wide
        @close="closeRelease"
        @submit="save"
      >
        <Alert
          v-if="status !== 'ready'"
          type="warning"
        >
          {{ t(status === 'refreshing' ? 'pageView.refreshing' : 'pageView.stale') }}
          <Button
            v-if="status === 'stale'"
            :disabled="busy || reviewBusy()"
            @click="refresh"
            >{{ t('oneTimeRecovery.retryRefresh') }}</Button
          >
        </Alert>
        <Alert
          v-else-if="reviewChanged"
          type="warning"
          >{{ t('versions.snapshotChanged') }}</Alert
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
            :disabled="blocked || !selected.length"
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
                  <span>{{ row.name }}</span>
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
          :blocked="blocked"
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
        <template #actions>
          <Button
            v-if="status === 'ready'"
            :disabled="reviewBusy() || busy"
            @click="refresh"
            >{{ t('pageView.refresh') }}</Button
          >
        </template>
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
.deployment-summary,
.deployment-instances > li {
  display: grid;
  gap: 14px;
  padding: 16px;
  border: 1px solid var(--color-border-2);
  border-radius: 8px;
  overflow-wrap: anywhere;
}
.deployment-summary {
  background: var(--color-fill-1);
}
.deployment-heading,
.deployment-instance-id {
  display: flex;
  align-items: center;
  gap: 12px;
}
.deployment-heading {
  justify-content: space-between;
}
.deployment-heading > strong {
  font-size: 22px;
}
.deployment-instance-id svg {
  flex: none;
  color: var(--color-text-3);
  font-size: 18px;
}
.deployment-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(180px, 100%), 1fr));
  gap: 12px 16px;
  margin: 0;
}
.deployment-fields dt {
  margin-bottom: 4px;
  color: var(--color-text-3);
  font-size: 12px;
}
.deployment-fields dd {
  margin: 0;
}
.deployment-generation {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.deployment-note,
.deployment-instances .error-notice {
  margin: 0;
}
.deployment-note {
  white-space: pre-wrap;
}
.deployment-instances {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
</style>
