<script setup lang="ts">
import StatusText from '../../../shared/src/StatusText.vue'
import { businessColumns } from '../../../shared/src/typography'
import { confirmDiscard } from '../../../shared/src/decision'
import { t } from '../../../shared/src/locale'
import { computed, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { Alert, Button, Table, Tag, Textarea, Select } from '@arco-design/web-vue'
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
import WorkspaceDrawer from '../../../shared/src/WorkspaceDrawer.vue'
import PageSkeleton from '../../../shared/src/PageSkeleton.vue'
import { useAction, usePageData } from '../../../shared/src/pageData'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { timestamp, uiMessage } from '../../../shared/src/api'
import { useListPosition } from '../../../shared/src/workspaceScroll'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading; params: URLSearchParams }>()
import { admin } from '../consoleAPI'
import type { Version } from '../consoleAPI'
import ReleasePerformance from '../ReleasePerformance.vue'
import DeploymentEvidence from '../DeploymentEvidence.vue'
import { deploymentLabels } from '../deploymentPresentation'
const access = useConsoleAccess()
const actorLabels = {
  account: 'versions.admin',
  operator_account: 'versions.operator',
  management_client: 'versions.client',
  external_operator: 'versions.external',
} as const
function publisher(row: Version) {
  return row.actor_name || t(actorLabels[row.actor_type])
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
watch(
  () => props.params.get('deployment'),
  (id) => {
    viewingId.value = id ? Number(id) : undefined
  },
  { immediate: true },
)
const viewing = computed(() => versions.value.find((version) => version.id === viewingId.value))
const changeKinds = {
  api: 'versions.changeKindApi',
  bundle: 'versions.changeKindBundle',
  rollback: 'versions.changeKindRollback',
  upstream: 'versions.changeKindUpstream',
  policy: 'versions.changeKindPolicy',
  system: 'versions.changeKindSystem',
} as const satisfies Record<Version['kind'], string>
const kindFilter = ref<Version['kind'] | ''>('')
const kindOptions = computed(() =>
  Object.entries(changeKinds).map(([value, key]) => ({ value, label: t(key) })),
)
const filteredVersions = computed(() =>
  kindFilter.value
    ? versions.value.filter((version) => version.kind === kindFilter.value)
    : versions.value,
)
let polling: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  polling = setInterval(() => {
    now.value = Date.now()
    if (
      saving.value ||
      (record.value && !diff.value) ||
      candidateReview.value?.isBusy() ||
      document.visibilityState !== 'visible'
    )
      return
    void refreshInBackground()
  }, 5000)
})
onBeforeUnmount(() => {
  clearInterval(polling)
})
const record = ref<{ id?: number; note: string }>()
const candidateReview = ref<{
  canReview: boolean
  review: () => void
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
  expires_at: string
  version_id?: number
  added: RouteChange[]
  changed: RouteChange[]
  removed: RouteChange[]
  validation_error?: string
}
const diff = ref<ReleaseDiff>()
const changes = computed(() =>
  diff.value
    ? (['removed', 'added', 'changed'] as const).flatMap((kind) =>
        diff.value![kind].map((row) => ({ ...row, kind })),
      )
    : [],
)
const isRemoval = computed(
  () => !!diff.value?.removed.length && !diff.value.added.length && !diff.value.changed.length,
)
const now = ref(Date.now())
const expired = computed(() => !!diff.value && Date.parse(diff.value.expires_at) <= now.value)
const reviewChanged = computed(
  () =>
    !!diff.value && (versions.value.find((v) => v.active)?.id ?? 0) !== diff.value.active_version,
)
const blocked = computed(() => status.value !== 'ready' || reviewChanged.value || expired.value)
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
async function canLeave() {
  return !reviewBusy() && (!hasWork() || (await confirmDiscard(t('draftGuard.release'))))
}
defineExpose({ canLeave })
async function closeRelease() {
  if (await canLeave()) record.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (reviewBusy() || hasWork()) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
async function changeSelection() {
  if (reviewBusy()) return
  if (candidateReview.value?.hasWork() && !(await confirmDiscard(t('versions.discardReview'))))
    return
  diff.value = undefined
  reviewRevision.value = undefined
}
watch(selected, () => {
  if (!record.value?.id) diff.value = undefined
})
async function previewSelected() {
  if (blocked.value) return
  return run(async () => {
    reviewRevision.value = undefined
    diff.value = await admin.send('publish/plan', 'POST', { api_ids: selected.value })
  })
}
async function openRelease(id?: number) {
  if (status.value !== 'ready') return
  diff.value = undefined
  reviewRevision.value = undefined
  selected.value = []
  apis.value = []
  record.value = { id, note: '' }
  return run(async () => {
    if (id) diff.value = await admin.send('versions/' + id + '/plan', 'POST', {})
    else {
      apis.value = await admin.list<APIRoute>('apis')
    }
  })
}
async function regenerate() {
  const entry = record.value
  if (!entry || reviewBusy()) return
  if (candidateReview.value?.hasWork() && !(await confirmDiscard(t('versions.discardReview'))))
    return
  await refresh()
  if (status.value !== 'ready' || record.value !== entry) return
  reviewRevision.value = undefined
  diff.value = undefined
  if (entry.id)
    return run(async () => {
      diff.value = await admin.send('versions/' + entry.id + '/plan', 'POST', {})
    })
  return previewSelected()
}
const noteTooLong = computed(() => new TextEncoder().encode(record.value?.note ?? '').length > 500)
function save() {
  const entry = record.value
  if (
    blocked.value ||
    !entry ||
    !access.can('releases:publish') ||
    noteTooLong.value ||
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
useListPosition(() => !!record.value)
</script>

<template>
  <PageView
    :parent="record ? { title: heading.title, href: '#versions', back: closeRelease } : undefined"
    :layout="record ? 'editor' : 'list'"
    :title="
      record
        ? record.id
          ? t('versions.rollbackTo', { id: record.id })
          : t('versions.publishARelease')
        : props.heading.title
    "
    :load-status="status"
    :reload-busy="busy"
    :load-error="error"
    :reload="!record || status === 'stale' ? refresh : undefined"
    ><template
      #actions
      v-if="!record"
    >
      <Button
        v-if="access.can('releases:publish')"
        type="primary"
        :disabled="status !== 'ready'"
        @click="openRelease()"
        >{{ t('console.publishRelease') }}</Button
      >
    </template>
    <section
      v-show="!record"
      class="panel list-surface"
    >
      <ListToolbar>
        <Select
          v-model="kindFilter"
          :options="kindOptions"
          :placeholder="t('versions.allChangeTypes')"
          :aria-label="t('versions.changeKind')"
          allow-clear
          class="list-toolbar__field"
        />
      </ListToolbar>
      <div class="table-wrap">
        <DataTable
          :action-column-width="144"
          :numeric-columns="[4, 5]"
          :column-widths="[126, 114, 186, undefined, 76, 86, 124, 124]"
          :column-min-widths="[undefined, undefined, undefined, 160]"
          v-if="filteredVersions.length"
          :rows="filteredVersions"
          :columns="[
            t('versions.number'),
            t('versions.changeKind'),
            t('versions.publishedAt'),
            t('versions.publishedBy'),
            t('versions.routes'),
            t('console.upstreams'),
            t('deployment.historicalState'),
            t('deployment.currentState'),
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
                >{{ t('versions.activeShort') }}</small
              ></template
            >
            <template v-if="column === 1">{{ t(changeKinds[r.kind]) }}</template>
            <template v-if="column === 2">{{ timestamp(r.created_at) }}</template>
            <template v-if="column === 3">{{ publisher(r) }}</template>
            <template v-if="column === 4">{{ r.route_count }}</template>
            <template v-if="column === 5">{{ r.upstream_count }}</template>
            <template v-if="column === 6">
              <StatusText
                :status="deploymentLabels[r.deployment.status].status"
                :text="t(deploymentLabels[r.deployment.status].text)"
              />
            </template>
            <template v-if="column === 7 && r.current_deployment">
              <StatusText
                :status="deploymentLabels[r.current_deployment.status].status"
                :text="t(deploymentLabels[r.current_deployment.status].text)"
              />
            </template>
            <template v-if="column === 8"
              ><Button
                type="text"
                @click="viewingId = r.id"
                >{{ t('deployment.viewInstances') }}</Button
              >
              <Button
                v-if="r.can_restore && access.can('releases:rollback')"
                type="text"
                :aria-label="t('versions.rollbackTo', { id: r.id })"
                :disabled="status !== 'ready'"
                @click="openRelease(r.id)"
                >{{ t('versions.restore') }}</Button
              ></template
            >
          </template>
        </DataTable>
        <EmptyState v-else />
      </div>
    </section>

    <section
      v-if="record"
      class="panel release-editor"
    >
      <Alert
        v-if="reviewChanged || expired"
        type="warning"
        >{{ t(expired ? 'versions.expired' : 'versions.snapshotChanged') }}</Alert
      >
      <p class="muted">
        {{
          t(
            record.id
              ? 'versions.restoreThisReleaseSRoutesAndUpstreamsCurrent'
              : 'workspace.selectedOnly',
          )
        }}
      </p>
      <Alert
        v-if="actionError || diff?.validation_error"
        type="error"
        >{{ uiMessage(actionError || diff?.validation_error || '') }}</Alert
      >
      <PageSkeleton
        v-if="saving && !diff && (record.id || !apis.length)"
        layout="editor"
      />
      <APISelection
        v-else-if="!record.id && !diff"
        v-model="selected"
        :apis="apis"
        :legend="t('workspace.publishSelected')"
        :empty="t('apIs.noApisConfigured')"
      />
      <template v-if="diff">
        <div class="release-baseline">
          <h3>
            {{
              diff.active_version
                ? t('versions.compareToActive', { id: diff.active_version })
                : t('versions.compareToEmpty')
            }}
          </h3>
          <Button
            v-if="!record.id"
            type="text"
            :disabled="reviewBusy()"
            @click="changeSelection"
            >{{ t('versions.changeSelection') }}</Button
          >
        </div>
        <Alert
          v-if="diff.removed.length"
          type="warning"
          >{{ t('versions.removalImpact', { count: diff.removed.length }) }}</Alert
        >
        <Table
          :data="changes"
          row-key="id"
          :pagination="false"
          :bordered="false"
          :columns="
            businessColumns([
              { title: t('versions.changeKind'), slotName: 'kind', width: 116 },
              { title: t('common.name'), dataIndex: 'name', width: 180 },
              { title: t('versions.endpoint'), slotName: 'route' },
            ])
          "
          :scroll="{ x: 660 }"
        >
          <template #kind="{ record: row }">
            <Tag
              :color="row.kind === 'removed' ? 'red' : row.kind === 'added' ? 'green' : 'blue'"
              >{{
                t(
                  row.kind === 'removed'
                    ? 'versions.removed'
                    : row.kind === 'added'
                      ? 'versions.added'
                      : 'versions.changed',
                )
              }}</Tag
            >
          </template>
          <template #route="{ record: row }">
            <code>{{ row.method }} {{ row.path }}</code>
            <p
              v-if="row.fields?.length"
              class="muted"
            >
              {{ row.fields.join(', ') }}
            </p>
            <p
              v-for="warning in row.warnings"
              :key="warning"
            >
              {{ warning }}
            </p>
            <p v-if="row.exposed_fields?.length">
              <Tag color="orange">{{ t('versions.newPublicResponseFields') }}</Tag>
              {{ row.exposed_fields.join(', ') }}
            </p>
          </template>
        </Table>
        <EffectiveGovernanceView
          :policies="diff.effective_governance"
          :names="
            Object.fromEntries(
              [
                ...apis,
                ...changes,
                ...diff.candidates.map((c) => ({ id: c.api_id, name: c.name })),
              ].map((api) => [api.id, api.name]),
            )
          "
        />
        <CandidateReview
          ref="candidateReview"
          :key="diff.id"
          v-model="reviewRevision"
          :plan="diff"
          :blocked="blocked"
          external-action
        />
        <label class="release-note"
          >{{ t('common.notes') }}
          <Textarea
            v-model="record.note"
            :placeholder="t('apiBundles.releaseNoteExample')"
            :auto-size="{ minRows: 2, maxRows: 6 }"
            :error="noteTooLong"
            :textarea-attrs="{ 'aria-label': t('common.notes') }"
          />
          <span
            v-if="noteTooLong"
            class="error-notice"
            >{{ t('versions.noteLimit') }}</span
          >
        </label>
      </template>
    </section>
    <template
      v-if="record"
      #footer
    >
      <div class="release-actions">
        <span v-if="diff && reviewRevision && !access.can('releases:publish')">{{
          t('versions.publishRestricted')
        }}</span>
        <span v-if="diff && !access.can('releases:review')">{{
          t('versions.reviewRestricted')
        }}</span>
        <Button
          :disabled="reviewBusy()"
          @click="closeRelease"
          >{{ t('common.cancel') }}</Button
        >
        <Button
          v-if="record.id || diff"
          :disabled="reviewBusy() || busy || status !== 'ready'"
          @click="regenerate"
          >{{ t('versions.regenerate') }}</Button
        >
        <Button
          v-if="!record.id && !diff"
          type="primary"
          :disabled="blocked || !selected.length"
          :loading="saving"
          @click="previewSelected"
          >{{ t('workspace.preview') }}</Button
        >
        <Button
          v-else-if="diff && !reviewRevision && access.can('releases:review')"
          type="primary"
          :disabled="blocked || !candidateReview?.canReview || !!diff.validation_error"
          :loading="candidateReview?.isBusy()"
          @click="candidateReview?.review()"
          >{{
            t(
              diff.candidates.length
                ? 'review.confirm'
                : isRemoval
                  ? 'review.removal'
                  : 'review.impact',
            )
          }}</Button
        >
        <Button
          v-else-if="diff && reviewRevision && access.can('releases:publish')"
          type="primary"
          :status="diff.removed.length ? 'danger' : 'normal'"
          :disabled="blocked || noteTooLong || reviewBusy() || !!diff.validation_error"
          :loading="saving"
          @click="save"
          >{{ t(record.id ? 'versions.confirmApiRecovery' : 'console.publishRelease') }}</Button
        >
      </div>
    </template>
    <template #dialogs>
      <MockRecovery
        v-if="recoveryMock"
        :mock="recoveryMock"
        @close="closeRecoveryMock"
      />
      <WorkspaceDrawer
        v-if="viewing"
        visible
        mask-closable
        width="min(600px, 100vw)"
        :title="t('versions.deploymentTitle', { id: viewing.id })"
        @cancel="viewingId = undefined"
      >
        <section class="deployment-summary">
          <p>
            {{ t(changeKinds[viewing.kind]) }} · {{ publisher(viewing) }} ·
            {{ timestamp(viewing.created_at) }}
          </p>
          <p
            v-if="viewing.note"
            class="deployment-note"
          >
            {{ viewing.note }}
          </p>
        </section>
        <ReleasePerformance
          v-if="
            access.can('logs:read') && access.can('apis:read') && access.can('applications:read')
          "
          :key="viewing.id"
          :version="viewing.id"
          :versions="versions"
          :rollback="access.can('releases:rollback')"
          @restore="
            (id) => {
              viewingId = undefined
              openRelease(id)
            }
          "
        />
        <DeploymentEvidence
          v-if="viewing.current_deployment"
          :deployment="viewing.current_deployment"
          current
        />
        <DeploymentEvidence :deployment="viewing.deployment" />
      </WorkspaceDrawer>
    </template>
  </PageView>
</template>
<style scoped>
.release-editor {
  display: grid;
  gap: 20px;
  min-width: 0;
  grid-template-columns: minmax(0, 1fr);
  max-width: 1120px;
  margin: 0 auto;
  padding: 24px;
  overflow-wrap: anywhere;
}
.release-baseline,
.release-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: space-between;
}
.release-actions {
  justify-content: flex-end;
  background: var(--color-bg-2);
  padding: 12px 24px;
  border-top: 1px solid var(--color-border-2);
}
.release-note,
.deployment-summary {
  display: grid;
  gap: 8px;
  overflow-wrap: anywhere;
}
.deployment-summary {
  color: var(--color-text-2);
  padding-bottom: 16px;
  border-bottom: 1px solid var(--color-border-2);
}
.deployment-note {
  color: var(--color-text-2);
  white-space: pre-wrap;
}
</style>
