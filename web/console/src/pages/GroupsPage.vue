<script setup lang="ts">
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Button, Card, Input, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import SearchForm from '../../../shared/src/SearchForm.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Group } from '../consoleAPI'
const {
  data: groups,
  busy,
  error,
  status,
  refresh,
} = usePageData(() => admin.list<Group>('groups'), [])
providePageVisibility(status, refresh)
const { busy: saving, error: actionError, run } = useAction()
const record = ref<Group>()
const initialRecord = ref('')
const originalGroup = ref<Group>()
const changed = computed(() => {
  if (!originalGroup.value || status.value !== 'ready') return false
  const current = groups.value.find((group) => group.id === originalGroup.value?.id)
  return (
    !current ||
    current.name !== originalGroup.value.name ||
    current.key !== originalGroup.value.key ||
    current.description !== originalGroup.value.description
  )
})
const dirty = computed(() => !!record.value && JSON.stringify(record.value) !== initialRecord.value)
function canLeave() {
  return !saving.value && (!dirty.value || window.confirm(t('draftGuard.group')))
}
defineExpose({ canLeave })
function closeGroup() {
  if (canLeave()) record.value = undefined
}
function beforeUnload(event: BeforeUnloadEvent) {
  if (saving.value || dirty.value) {
    event.preventDefault()
    event.returnValue = ''
  }
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onUnmounted(() => window.removeEventListener('beforeunload', beforeUnload))
function openGroup(row?: Group) {
  if (status.value !== 'ready' || saving.value) return
  actionError.value = ''
  originalGroup.value = row ? { ...row } : undefined
  record.value = row ? { ...row } : { id: '', name: '', description: '' }
  initialRecord.value = JSON.stringify(record.value)
}
function save() {
  const entry = record.value
  if (!entry || status.value !== 'ready' || changed.value || saving.value) return
  return run(async () => {
    await admin.send(entry.id ? 'groups/' + entry.id : 'groups', entry.id ? 'PUT' : 'POST', {
      name: entry.name,
      key: entry.key || undefined,
      description: entry.description,
    })
    record.value = undefined
    await refresh()
  }, t('enableDialog.changesSaved'))
}

const { draftSearch, search, applySearch, clearSearch, matches } = useSearch()
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :load-error="error"
    :reload-busy="busy"
    :reload="refresh"
  >
    <template #actions>
      <Button
        v-if="access.isAdmin()"
        type="primary"
        :disabled="status !== 'ready' || saving"
        @click="openGroup()"
        >{{ t('groups.newGroup') }}</Button
      >
    </template>
    <Card :bordered="false">
      <SearchForm
        class="toolbar"
        @search="applySearch"
      >
        <Input
          v-model="draftSearch"
          :placeholder="t('common.filterList')"
          :input-attrs="{ 'aria-label': t('common.filterList') }"
          allow-clear
        />
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          v-if="groups.filter((r) => matches([r.name, r.description])).length"
          :rows="groups.filter((r) => matches([r.name, r.description]))"
          :column-widths="[220, undefined, 96]"
          :columns="[t('groups.groupName'), t('common.description'), t('common.actions')]"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small v-if="r.key"
                ><code>{{ r.key }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ r.description || '-' }}</template>
            <template v-if="column === 2"
              ><Button
                v-if="access.can('groups:write', 'api_group', r.id)"
                type="text"
                :disabled="status !== 'ready' || saving"
                :aria-label="
                  t('rowActions.resource', { action: t('apIs.edit'), name: r.name, id: r.id })
                "
                @click="openGroup(r)"
                >{{ t('apIs.edit') }}</Button
              ></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? t('groups.noMatchingGroups') : t('groups.noApiGroupsYet')"
          ><Button
            v-if="search"
            @click="clearSearch"
            >{{ t('apiUx.clearFilters') }}</Button
          ></EmptyState
        >
      </div>
    </Card>
    <template #dialogs>
      <Modal
        v-if="record"
        :visible="['ready', 'refreshing', 'stale'].includes(status)"
        :title="record.id ? t('groups.editApiGroup') : t('groups.newApiGroup')"
        :submit="t('common.save')"
        :busy="saving"
        :submit-disabled="status !== 'ready' || changed"
        :error="actionError"
        @close="closeGroup"
        @submit="save"
      >
        <p
          v-if="status !== 'ready'"
          role="status"
        >
          {{ t('pageView.writeUnavailable') }}
        </p>
        <p
          v-else-if="changed"
          role="alert"
        >
          {{ t('pageView.recordChanged') }}
        </p>
        <label
          >{{ t('common.name')
          }}<Input
            v-model="record.name"
            :disabled="saving"
            :placeholder="t('groups.nameExample')"
            :input-attrs="{ required: true }"
            :max-length="120"
        /></label>
        <label
          >{{ t('groups.stableGroupKey')
          }}<Input
            v-model="record.key"
            :disabled="saving"
            :readonly="Boolean(record.id)"
            :max-length="80"
            placeholder="orders"
        /></label>
        <label
          >{{ t('common.description')
          }}<Textarea
            v-model="record.description"
            :disabled="saving"
            :placeholder="t('groups.descriptionExample')"
            :auto-size="{ minRows: 3 }"
        /></label>
      </Modal>
    </template>
  </PageView>
</template>
