<script setup lang="ts">
import { confirmDiscard } from '../../../shared/src/decision'
import SuggestKey from '../SuggestKey.vue'
import { providePageVisibility } from '../../../shared/src/pageVisibility'
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { IconRefresh } from '@arco-design/web-vue/es/icon'
import { Button, Input, Textarea } from '@arco-design/web-vue'
import CopyButton from '../../../shared/src/CopyButton.vue'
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
async function canLeave() {
  return !saving.value && (!dirty.value || (await confirmDiscard(t('draftGuard.group'))))
}
defineExpose({ canLeave })
async function closeGroup() {
  if (await canLeave()) record.value = undefined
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
async function save() {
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
const page = ref(1)
const pageSize = ref(10)
const visibleGroups = computed(() =>
  groups.value.filter((row) => matches([row.name, row.description])),
)
watch(search, () => {
  page.value = 1
})
</script>

<template>
  <PageView
    layout="list"
    :title="props.heading.title"
    :description="props.heading.description"
    :load-status="status"
    :load-error="error"
    :reload="status === 'initial-error' ? refresh : undefined"
  >
    <section class="panel list-surface">
      <SearchForm @search="applySearch">
        <template #query>
          <Input
            v-model="draftSearch"
            :placeholder="t('groups.searchExample')"
            :input-attrs="{ 'aria-label': t('groups.searchExample') }"
            allow-clear
          />
        </template>
        <template #tools>
          <Button
            v-if="access.isAdmin()"
            type="primary"
            :disabled="status !== 'ready' || saving"
            @click="openGroup()"
            >{{ t('groups.newGroup') }}</Button
          >
          <Button
            shape="square"
            :loading="busy"
            :aria-label="t('pageView.refresh')"
            @click="refresh"
          >
            <template #icon><IconRefresh /></template>
          </Button>
        </template>
      </SearchForm>
      <div class="table-wrap">
        <DataTable
          :action-column-width="96"
          v-model:page="page"
          v-model:page-size="pageSize"
          :scroll-key="`${search}/${page}/${pageSize}`"
          :rows="visibleGroups"
          :column-widths="[220]"
          :columns="[t('groups.groupName'), t('common.description'), t('common.actions')]"
        >
          <template #default="{ row: r, column }">
            <span v-if="column === 0">{{ r.name }}</span>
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
          <template #empty>
            <EmptyState
              ><Button
                v-if="search"
                type="text"
                @click="clearSearch"
                >{{ t('apiUx.clearFilters') }}</Button
              ></EmptyState
            >
          </template>
        </DataTable>
      </div>
    </section>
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
        <p v-if="record.key">
          <code>{{ record.key }}</code>
          <CopyButton
            :value="record.key"
            :name="t('groups.stableGroupKey')"
          />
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
        <label v-if="!record.id"
          >{{ t('groups.stableGroupKey')
          }}<Input
            v-model="record.key"
            :disabled="saving"
            :max-length="80"
            placeholder="orders"
            ><template #suffix
              ><SuggestKey
                v-if="!record.id"
                v-model="record.key"
                :name="record.name"
                :disabled="saving"
                prefix="group" /></template></Input
        ></label>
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
