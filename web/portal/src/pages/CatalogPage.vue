<script setup lang="ts">
import { computed, ref } from 'vue'
import { Button } from '@arco-design/web-vue'
import DataTable from '../../../shared/src/DataTable.vue'
import EmptyState from '../../../shared/src/EmptyState.vue'
import Modal from '../../../shared/src/Modal.vue'
import { usePageData } from '../../../shared/src/pageData'
import PageView from '../../../shared/src/PageView.vue'
import type { PageHeading } from '../../../shared/src/pageData'
const props = defineProps<{ heading: PageHeading }>()
import PermissionDialog from '../PermissionDialog.vue'
import type { APIRoute } from '../../../shared/src/api'
import { portal } from '../portalAPI'

const emit = defineEmits<{ debug: [id: string] }>()
const { data: apis, busy, error, refresh } = usePageData(() => portal.list<APIRoute>('catalog'), [])
const search = ref('')
const selectedApi = ref<APIRoute>()
const requestAPI = ref<APIRoute>()
function permissionSaved() {
  requestAPI.value = undefined
  void refresh()
}
const matching = computed(() =>
  apis.value.filter((api) => {
    const query = search.value.trim().toLocaleLowerCase()
    return [api.name, api.path, api.group].some((value) => value?.toLocaleLowerCase().includes(query))
  }),
)
function openPermission(api: APIRoute) {
  selectedApi.value = undefined
  requestAPI.value = api
}
function debug(api: APIRoute) {
  emit('debug', api.id ?? '')
}
</script>

<template>
  <PageView
    :title="props.heading.title"
    :description="props.heading.description"
    :busy="busy"
    :error="error"
    :reload="refresh"
  >
    <template #actions>
      <a v-if="apis.length" class="primary-link" href="/manage/portal/openapi.json" download="openapi.json"
        >下载全部文档</a
      >
    </template>
    <section class="panel">
      <div class="toolbar">
        <input v-model="search" type="search" aria-label="搜索 API" placeholder="搜索名称、路径或分组" />
      </div>
      <EmptyState
        v-if="!matching.length"
        :title="search ? '没有匹配的 API' : '暂未发布 API'"
        detail="API 发布后，可在这里查阅文档、申请权限或跳转调试。"
      />
      <div v-else class="table-wrap">
        <DataTable :rows="matching" :columns="['接口 / 路由', '分组', '操作']">
          <template #default="{ row, column }">
            <template v-if="column === 0"
              ><strong>{{ row.name }}</strong
              ><small class="path"
                ><span class="pill">{{ row.method }}</span
                ><code>{{ row.path }}</code></small
              ></template
            >
            <template v-if="column === 1">{{ row.group || '—' }}</template>
            <template v-if="column === 2"
              ><div class="table-actions">
                <Button type="text" @click="selectedApi = row">查看文档</Button
                ><Button type="text" @click="openPermission(row)">申请权限</Button
                ><Button type="text" @click="debug(row)">调试</Button>
              </div></template
            >
          </template>
        </DataTable>
      </div>
    </section>
    <Modal v-if="selectedApi" :title="selectedApi.name" :busy="false" wide @close="selectedApi = undefined">
      <p class="path">
        <span class="pill good">{{ selectedApi.method }}</span><code>{{ selectedApi.path }}</code>
      </p>
      <p v-if="selectedApi.description">{{ selectedApi.description }}</p>
      <fieldset>
        <legend>请求参数</legend>
        <div v-if="selectedApi.request?.length" class="table-wrap">
          <DataTable :rows="selectedApi.request" :columns="['字段', '类型', '要求']">
            <template #default="{ row: field, column }">
              <template v-if="column === 0"
                ><code>{{ field.from }}</code></template
              >
              <template v-if="column === 1">{{ field.type || '默认' }}</template>
              <template v-if="column === 2">{{ field.required ? '必填' : '选填' }}</template>
            </template>
          </DataTable>
        </div>
        <p v-else>未声明请求参数。</p>
      </fieldset>
      <fieldset>
        <legend>公开响应字段</legend>
        <ul v-if="selectedApi.response?.length">
          <li v-for="field in selectedApi.response" :key="field.to">
            <code>data.{{ field.to }}</code>
          </li>
        </ul>
        <p v-else>未声明公开业务字段。</p>
      </fieldset>
      <fieldset v-if="selectedApi.errors?.length">
        <legend>错误码</legend>
        <ul>
          <li v-for="rule in selectedApi.errors" :key="rule.code">
            <code>{{ rule.status }} {{ rule.code }}</code> · {{ rule.message }}
          </li>
        </ul>
      </fieldset>
      <div class="action-row">
        <a
          class="primary-link"
          :href="'/manage/portal/catalog/' + selectedApi.id + '/openapi.json'"
          download="openapi.json"
          >下载 OpenAPI</a
        >
        <Button @click="openPermission(selectedApi)">申请权限</Button>
        <Button @click="debug(selectedApi)">在线调试</Button>
      </div>
    </Modal>

    <template #dialogs>
      <PermissionDialog
        v-if="requestAPI"
        :api="requestAPI"
        :apis="apis"
        @close="requestAPI = undefined"
        @saved="permissionSaved"
      />
    </template>
  </PageView>
</template>
