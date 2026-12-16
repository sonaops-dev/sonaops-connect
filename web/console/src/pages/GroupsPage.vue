<script setup lang="ts">
import { useConsoleAccess } from '../access'
import { t } from '../../../shared/src/locale'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Button, Input, Textarea } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { useSearch } from '../../../shared/src/useSearch'
import { useAction, usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const access = useConsoleAccess()
const props = defineProps<{ heading: PageHeading }>()
import { admin } from '../consoleAPI'
import type { Group } from '../consoleAPI'
const { data: groups, busy, error, refresh } = usePageData(() => admin.list<Group>('groups'), [])
const { busy: saving, error: actionError, run } = useAction()
const record = ref<Group>()
const initialRecord = ref('')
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
  actionError.value = ''
  record.value = row ? { ...row } : { id: '', name: '', description: '' }
  initialRecord.value = JSON.stringify(record.value)
}
function save() {
  const entry = record.value
  if (!entry) return
  return run(async () => {
    await admin.send(entry.id ? 'groups/' + entry.id : 'groups', entry.id ? 'PUT' : 'POST', {
      name: entry.name,
      key: entry.key || undefined,
      description: entry.description,
    })
    record.value = undefined
    void refresh()
  }, t('enableDialog.changesSaved'))
}

const { search, matches } = useSearch()
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :load-error="error"
    :reload="refresh"
  >
    <template #actions>
      <Button
        v-if="access.isAdmin()"
        type="primary"
        @click="openGroup()"
        >{{ t('groups.newGroup') }}</Button
      >
    </template>
    <section class="panel">
      <div class="toolbar">
        <Input
          v-model="search"
          :placeholder="t('common.filterList')"
          :input-attrs="{ 'aria-label': t('common.filterList') }"
          allow-clear
        />
      </div>
      <div class="table-wrap">
        <DataTable
          v-if="groups.filter((r) => matches([r.name, r.description])).length"
          :rows="groups.filter((r) => matches([r.name, r.description]))"
          :columns="[t('groups.groupName'), t('common.description'), t('common.actions')]"
        >
          <template #default="{ row: r, column }">
            <template v-if="column === 0"
              ><strong>{{ r.name }}</strong
              ><small v-if="r.key"
                ><code>{{ r.key }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ r.description || '—' }}</template>
            <template v-if="column === 2"
              ><Button
                v-if="access.can('groups:write', 'api_group', r.id)"
                type="text"
                @click="openGroup(r)"
                >{{ t('apIs.edit') }}</Button
              ></template
            >
          </template>
        </DataTable>
        <EmptyState
          v-else
          :title="search ? t('groups.noMatchingGroups') : t('groups.noApiGroupsYet')"
          :detail="t('groups.createAnApiGroupBeforeAssigningApisTo')"
        />
      </div>
    </section>
    <template #dialogs>
      <Modal
        v-if="record"
        :title="record.id ? t('groups.editApiGroup') : t('groups.newApiGroup')"
        :submit="t('common.save')"
        :busy="saving"
        :error="actionError"
        @close="closeGroup"
        @submit="save"
      >
        <label
          >{{ t('common.name')
          }}<Input
            v-model="record.name"
            :placeholder="t('groups.nameExample')"
            :input-attrs="{ required: true }"
            :max-length="120"
        /></label>
        <label
          >{{ t('groups.stableGroupKey')
          }}<Input
            v-model="record.key"
            :readonly="Boolean(record.id)"
            :max-length="80"
            placeholder="orders"
        /></label>
        <label
          >{{ t('common.description')
          }}<Textarea
            v-model="record.description"
            :placeholder="t('groups.descriptionExample')"
            :auto-size="{ minRows: 3 }"
        /></label>
      </Modal>
    </template>
  </PageView>
</template>
