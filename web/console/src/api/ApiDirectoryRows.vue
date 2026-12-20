<script setup lang="ts">
import { Button, Doption, Dropdown } from '@arco-design/web-vue'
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

defineProps<{
  rows: APIListItem[]
  blocked: boolean
  href: (row: APIListItem) => string
  canTest: (row: APIListItem) => boolean
}>()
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
  <ul class="api-directory">
    <li
      v-for="row in rows"
      :key="row.id"
      class="api-directory-row"
    >
      <div class="api-identity">
        <a :href="href(row)">{{ row.name }}</a>
        <span class="api-affiliation">{{
          [row.product, row.group].filter(Boolean).join(' · ')
        }}</span>
        <div
          v-if="row.path"
          class="api-path"
        >
          <HttpMethod :method="row.method" />
          <code>{{ row.path }}</code>
          <CopyButton
            :value="row.path"
            :name="t('routeForm.publicPath')"
          />
        </div>
      </div>
      <div class="api-state">
        <StatusText
          :status="publicationLabels[row.publication_status].tone"
          :text="t(publicationLabels[row.publication_status].label)"
        />
        <StatusText
          :status="row.enabled ? 'success' : 'normal'"
          :text="t(row.enabled ? 'common.enabled' : 'common.disabled')"
        />
        <StatusText
          :status="testEvidenceTone(row.test_status)"
          :text="t(testEvidenceLabels[row.test_status])"
        />
        <span
          v-if="
            row.publish_blocker &&
            row.publish_blocker !== 'unchanged' &&
            access.can('releases:publish', 'api', row.id)
          "
          class="muted"
          >{{ t(publishBlockerLabels[row.publish_blocker]) }}</span
        >
      </div>
      <div class="api-actions">
        <Button
          v-if="canTest(row)"
          type="text"
          :disabled="blocked"
          :aria-label="
            t('rowActions.resource', { action: t('apIs.testApi'), name: row.name, id: row.path })
          "
          @click="emit('test', row)"
          >{{ t('apIs.testShort') }}</Button
        >
        <Dropdown
          v-if="access.isAdmin()"
          trigger="click"
          position="br"
        >
          <Button
            type="text"
            :disabled="blocked"
            :aria-label="t('apIs.moreActionsFor', { name: row.name, id: row.path })"
            >{{ t('apIs.more') }}</Button
          >
          <template #content>
            <Doption @click="emit('copy', row)">{{ t('workspace.copy') }}</Doption>
            <Doption
              v-if="!row.publish_blocker"
              @click="emit('preview', row)"
              >{{ t('workspace.preview') }}</Doption
            >
            <Doption @click="emit('toggle', row)">{{
              t(row.enabled ? 'enableDialog.disable' : 'enableDialog.enable')
            }}</Doption>
          </template>
        </Dropdown>
      </div>
    </li>
  </ul>
</template>

<style scoped>
.api-directory {
  container: api-directory / inline-size;
  margin: 16px 0 0;
  padding: 0;
  list-style: none;
  border-top: 1px solid var(--color-border-1);
}
.api-directory-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(128px, auto) auto;
  align-items: center;
  gap: 12px 16px;
  padding: 12px 0;
  border-bottom: 1px solid var(--color-border-1);
}
.api-identity {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.api-identity a,
.api-affiliation,
.api-path code {
  overflow-wrap: anywhere;
}
.api-identity a {
  width: fit-content;
  max-width: 100%;
  font-weight: 500;
}
.api-affiliation {
  font-size: 12px;
  color: var(--color-text-2);
}
.api-path,
.api-state,
.api-actions {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 8px;
}
.api-path {
  color: var(--color-text-2);
}
.api-state {
  align-items: start;
  flex-direction: column;
}
@container api-directory (max-width: 620px) {
  .api-directory-row {
    grid-template-columns: minmax(0, 1fr) auto;
  }
  .api-identity {
    grid-column: 1 / -1;
  }
  .api-state {
    flex-direction: row;
  }
}
</style>
