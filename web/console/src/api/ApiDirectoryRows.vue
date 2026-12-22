<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button, Doption, Dropdown } from '@arco-design/web-vue'
import { IconDown, IconRight } from '@arco-design/web-vue/es/icon'
import { t, type MessageKey } from '../../../shared/src/locale'
import type {
  APIPublicationStatus,
  APIPublishBlocker,
} from '../../../shared/src/managementContracts.generated'
import CopyButton from '../../../shared/src/CopyButton.vue'
import HttpMethod from '../../../shared/src/HttpMethod.vue'
import StatusText from '../../../shared/src/StatusText.vue'
import type { APIListItem } from '../consoleAPI'
import { useConsoleAccess } from '../access'
import { testEvidenceLabels, testEvidenceTone } from './testEvidencePresentation'

const props = defineProps<{
  rows: APIListItem[]
  blocked: boolean
  href: (row: APIListItem) => string
  canTest: (row: APIListItem) => boolean
  canCopy: (row: APIListItem) => boolean
}>()
const groups = computed(() => {
  const byFamily = new Map<string, APIListItem[]>()
  for (const row of props.rows) {
    const key = row.family_id
    const family = byFamily.get(key)
    if (family) family.push(row)
    else byFamily.set(key, [row])
  }
  return Array.from(byFamily, ([key, versions]) => ({ key, name: versions[0].name, versions }))
})
const expanded = ref(new Set<string>())
function toggleFamily(key: string) {
  if (expanded.value.has(key)) expanded.value.delete(key)
  else expanded.value.add(key)
}
const emit = defineEmits<{
  test: [row: APIListItem]
  preview: [row: APIListItem]
  copy: [row: APIListItem]
  toggle: [row: APIListItem]
}>()
const access = useConsoleAccess()
const publishBlockerLabels = {
  api_disabled: 'apiTesting.disabled',
  service_disabled: 'apiTesting.serviceDisabled',
  service_unapplied: 'apiTesting.pendingService',
} as const satisfies Record<Exclude<APIPublishBlocker, 'unchanged'>, MessageKey>
const publicationLabels = {
  draft: { label: 'serviceRelease.draft', tone: 'normal' },
  published: { label: 'serviceChanges.published', tone: 'success' },
  unpublished_changes: { label: 'workspace.unpublished', tone: 'warning' },
} as const satisfies Record<
  APIPublicationStatus,
  { label: MessageKey; tone: 'normal' | 'success' | 'warning' }
>
</script>

<template>
  <div class="api-directory">
    <table class="api-table">
      <colgroup>
        <col class="col-name" />
        <col class="col-affiliation" />
        <col />
        <col class="col-publication" />
        <col class="col-availability" />
        <col class="col-testing" />
        <col class="col-actions" />
      </colgroup>
      <thead>
        <tr>
          <th scope="col">{{ t('routeForm.apiName') }}</th>
          <th scope="col">{{ t('apIs.productGroup') }}</th>
          <th scope="col">{{ t('apIs.methodAndAddress') }}</th>
          <th scope="col">{{ t('apIs.release') }}</th>
          <th scope="col">{{ t('apIs.availability') }}</th>
          <th scope="col">{{ t('apIs.testShort') }}</th>
          <th scope="col">{{ t('common.actions') }}</th>
        </tr>
      </thead>
      <tbody
        v-for="group in groups"
        :key="group.key"
        :aria-label="group.versions.length > 1 ? group.name : undefined"
      >
        <tr
          v-for="(row, index) in expanded.has(group.key)
            ? group.versions
            : group.versions.slice(0, 1)"
          :key="row.id"
          class="api-row"
          :class="{ 'api-row-older': index > 0 }"
        >
          <th
            scope="row"
            class="api-name"
          >
            <div class="api-name-items">
              <Button
                v-if="index === 0 && group.versions.length > 1"
                type="text"
                size="small"
                shape="square"
                :aria-expanded="expanded.has(group.key)"
                :aria-label="
                  t(expanded.has(group.key) ? 'apIs.hideVersions' : 'apIs.showVersions', {
                    name: group.name,
                    count: group.versions.length,
                  })
                "
                @click="toggleFamily(group.key)"
              >
                <template #icon
                  ><IconDown v-if="expanded.has(group.key)" /><IconRight v-else
                /></template>
              </Button>
              <a
                :href="href(row)"
                :aria-label="[row.name, row.api_version].filter(Boolean).join(' · ')"
              >
                <span v-if="index === 0 || row.name !== group.name || !row.api_version">
                  {{ row.name }}
                </span>
                <code v-if="row.api_version">{{ row.api_version }}</code>
              </a>
            </div>
          </th>
          <td
            class="api-cell api-affiliation"
            :data-label="t('apIs.productGroup')"
          >
            {{ [row.product, row.group].filter(Boolean).join(' · ') }}
          </td>
          <td
            class="api-cell api-address"
            :data-label="t('apIs.methodAndAddress')"
          >
            <div class="cell-items">
              <HttpMethod :method="row.method" />
              <code v-if="row.path">{{ row.path }}</code>
              <CopyButton
                v-if="row.path"
                :value="row.path"
                :name="t('routeForm.publicPath')"
              />
            </div>
          </td>
          <td
            class="api-cell api-publication"
            :data-label="t('apIs.release')"
          >
            <StatusText
              :status="publicationLabels[row.publication_status].tone"
              :text="t(publicationLabels[row.publication_status].label)"
            />
            <small
              v-if="
                row.publish_blocker &&
                row.publish_blocker !== 'unchanged' &&
                row.lifecycle_state !== 'retired' &&
                access.can('releases:publish', 'api', row.id)
              "
              class="publish-blocker"
              >{{ t(publishBlockerLabels[row.publish_blocker]) }}</small
            >
          </td>
          <td
            class="api-cell api-availability"
            :data-label="t('apIs.availability')"
          >
            <div class="cell-items">
              <StatusText
                v-if="row.lifecycle_state === 'retired'"
                status="normal"
                :text="t('apiVersion.retired')"
              />
              <StatusText
                v-else
                :status="row.enabled ? 'success' : 'normal'"
                :text="t(row.enabled ? 'common.enabled' : 'common.disabled')"
              />
              <StatusText
                v-if="row.lifecycle_state === 'deprecated'"
                status="warning"
                :text="t('apiVersion.deprecated')"
              />
            </div>
          </td>
          <td
            class="api-cell api-testing"
            :data-label="t('apIs.testShort')"
          >
            <div class="cell-items">
              <StatusText
                :status="testEvidenceTone(row.test_status)"
                :text="t(testEvidenceLabels[row.test_status])"
              />
              <Button
                v-if="canTest(row)"
                type="text"
                size="small"
                :disabled="blocked"
                :aria-label="
                  t('rowActions.resource', {
                    action: t('apIs.testApi'),
                    name: row.name,
                    id: row.path,
                  })
                "
                @click="emit('test', row)"
                >{{ t('apIs.testShort') }}</Button
              >
            </div>
          </td>
          <td class="api-actions">
            <Dropdown
              v-if="access.isAdmin() || canCopy(row)"
              trigger="click"
              position="br"
            >
              <Button
                type="text"
                size="small"
                :disabled="blocked"
                :aria-label="t('apIs.moreActionsFor', { name: row.name, id: row.path })"
                >{{ t('apIs.more') }}</Button
              >
              <template #content>
                <Doption
                  v-if="canCopy(row)"
                  @click="emit('copy', row)"
                  >{{ t('workspace.copy') }}</Doption
                >
                <Doption
                  v-if="
                    access.isAdmin() && !row.publish_blocker && row.lifecycle_state !== 'retired'
                  "
                  @click="emit('preview', row)"
                  >{{ t('workspace.preview') }}</Doption
                >
                <Doption
                  v-if="access.isAdmin() && row.lifecycle_state !== 'retired'"
                  @click="emit('toggle', row)"
                  >{{ t(row.enabled ? 'enableDialog.disable' : 'enableDialog.enable') }}</Doption
                >
              </template>
            </Dropdown>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<style scoped>
.api-directory {
  container: api-directory / inline-size;
  margin-block-start: 16px;
}
.api-table {
  width: 100%;
  table-layout: fixed;
  border-collapse: collapse;
  text-align: start;
}
.col-name {
  width: 18%;
}
.col-affiliation {
  width: 15%;
}
.col-publication {
  width: 12%;
}
.col-availability {
  width: 11%;
}
.col-testing {
  width: 13%;
}
.col-actions {
  width: 72px;
}
.api-table th,
.api-table td {
  padding: 12px 8px;
  text-align: start;
  vertical-align: top;
  overflow-wrap: anywhere;
  border-block-end: 1px solid var(--color-border-1);
}
.api-table thead th {
  color: var(--color-text-2);
  font-weight: 500;
  background: var(--color-fill-1);
}
.api-row-older {
  background: var(--color-fill-1);
}
.api-name {
  font-weight: 500;
}
.api-name-items {
  display: flex;
  align-items: baseline;
  gap: 4px;
  min-width: 0;
}
.api-name a,
.cell-items {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 3px 8px;
}
.api-name a {
  width: fit-content;
  min-width: 0;
}
.api-row-older .api-name-items {
  padding-inline-start: 28px;
}
.api-address code {
  overflow-wrap: anywhere;
}
.api-table .api-actions {
  text-align: end;
}
.publish-blocker {
  display: block;
  margin-block-start: 4px;
  color: var(--color-text-2);
}
@container api-directory (max-width: 840px) {
  .api-table,
  .api-table tbody {
    display: block;
  }
  .api-table colgroup,
  .api-table thead {
    display: none;
  }
  .api-row {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    grid-template-areas:
      'name name affiliation actions'
      'address address publication availability'
      'testing testing . .';
    gap: 12px 16px;
    padding: 12px 8px;
    border-block-end: 1px solid var(--color-border-1);
  }
  .api-table .api-row > * {
    padding: 0;
    border: 0;
  }
  .api-name {
    grid-area: name;
  }
  .api-affiliation {
    grid-area: affiliation;
  }
  .api-address {
    grid-area: address;
  }
  .api-publication {
    grid-area: publication;
  }
  .api-availability {
    grid-area: availability;
  }
  .api-testing {
    grid-area: testing;
  }
  .api-cell::before {
    display: block;
    color: var(--color-text-2);
    content: attr(data-label);
  }
  .api-table .api-actions {
    grid-area: actions;
  }
}
@container api-directory (max-width: 520px) {
  .api-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-areas:
      'name actions'
      'affiliation affiliation'
      'address address'
      'publication availability'
      'testing testing';
  }
}
</style>
