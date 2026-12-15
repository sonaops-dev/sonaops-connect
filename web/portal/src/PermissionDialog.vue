<script setup lang="ts">
import { ref } from 'vue'
import Modal from '../../shared/src/Modal.vue'
import { useAction, usePageData } from '../../shared/src/pageData'
import type { APIRoute, Application } from '../../shared/src/api'
import { portal } from './portalAPI'

const props = defineProps<{ api?: APIRoute; apis: APIRoute[] }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const draft = ref({ app: '', api: props.api?.id ?? '', note: '' })
const {
  data: applications,
  busy: loading,
  error: loadError,
} = usePageData(() => portal.list<Application>('applications'), [])
const { busy, error, run } = useAction()
function save() {
  return run(async () => {
    await portal.send('permissions', 'POST', {
      application_id: draft.value.app,
      api_id: draft.value.api,
      note: draft.value.note,
    })
    emit('saved')
  }, '操作已完成')
}
</script>

<template>
  <Modal
    title="申请 API 权限"
    :submit="loading ? undefined : '提交申请'"
    :busy="busy"
    :error="error || loadError"
    @close="emit('close')"
    @submit="save"
  >
    <div v-if="loading" class="loading" role="status">正在加载应用…</div>
    <template v-else>
      <p v-if="api">
        申请访问 <strong>{{ api.name }}</strong>
      </p>
      <label
        >应用<select v-model="draft.app" required aria-label="应用">
          <option value="" disabled>选择应用</option>
          <option v-for="row in applications.filter((row) => row.enabled)" :key="row.id" :value="row.id">
            {{ row.name }}
          </option>
        </select>
        <small v-if="!applications.some((row) => row.enabled)"
          >暂无已启用的应用。请在「我的应用」创建应用。</small
        >
      </label>
      <label v-if="!api"
        >API<select v-model="draft.api" required>
          <option value="" disabled>选择 API</option>
          <option v-for="row in apis" :key="row.id" :value="row.id">{{ row.name }}</option></select
        ><small v-if="!apis.length">目前没有已发布的 API。</small></label
      >
      <label>使用说明<textarea v-model="draft.note" rows="3" maxlength="500"></textarea></label>
    </template>
  </Modal>
</template>
