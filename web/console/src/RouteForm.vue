<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import type { APIRoute, Field } from '../../shared/src/api'
const props = defineProps<{
  route: APIRoute
  groups: { id: string; name: string }[]
  upstreams: { id: string; name: string; enabled: boolean }[]
}>()
const methods = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
const types = ['string', 'integer', 'number', 'boolean', 'object', 'array']
function addField(target: Field[]) {
  target.push({ from: '', to: '' })
}
</script>

<template>
  <div class="form-grid">
    <label>API 名称<input v-model="props.route.name" required maxlength="120" /></label>
    <label
      >所属分组<select v-model="props.route.group_id" required>
        <option value="" disabled>选择分组</option>
        <option v-for="row in groups" :key="row.id" :value="row.id">{{ row.name }}</option>
      </select></label
    >
    <label
      >公开方法<select v-model="props.route.method">
        <option v-for="method in methods" :key="method">{{ method }}</option>
      </select></label
    >
    <label>公开路径<input v-model="props.route.path" placeholder="/openapi/…" required /></label>
    <label
      >上游<select v-model="props.route.upstream_id" required aria-label="上游">
        <option value="" disabled>选择上游</option>
        <option v-for="row in upstreams" :key="row.id" :value="row.id" :disabled="!row.enabled">
          {{ row.name }}
        </option>
      </select></label
    >
    <label
      >上游方法<select v-model="props.route.upstream_method">
        <option v-for="method in methods" :key="method">{{ method }}</option>
      </select></label
    >
    <label class="full"
      >上游路径<input v-model="props.route.upstream_path" placeholder="/…" required
    /></label>
    <label
      >超时（毫秒）<input
        v-model.number="props.route.timeout_ms"
        type="number"
        min="100"
        max="10000"
        required
    /></label>
    <label
      >每应用限流（次 / 分钟）<input
        v-model.number="props.route.rate_per_minute"
        type="number"
        min="1"
        max="60000"
        required
    /></label>
    <label class="full"
      >接口说明<textarea v-model="props.route.description" rows="2" maxlength="4000"></textarea>
    </label>
  </div>
  <fieldset class="mapping">
    <legend>请求字段映射</legend>
    <p>使用 path.字段、query.字段或 body.字段。上游路径参数必须设为必填。</p>
    <div v-for="(field, i) in props.route.request" :key="i" class="map-row">
      <label
        >来源<input v-model="field.from" aria-label="请求字段来源" placeholder="query.id" required
      /></label>
      <label>目标<input v-model="field.to" aria-label="请求字段目标" placeholder="body.id" required /></label>
      <label
        >类型<select v-model="field.type">
          <option :value="undefined">保留类型</option>
          <option v-for="type in types" :key="type">{{ type }}</option>
        </select></label
      >
      <label class="checkbox-label"><input v-model="field.required" type="checkbox" />必填</label>
      <Button type="text" status="danger" @click="props.route.request.splice(i, 1)">移除</Button>
    </div>
    <Button size="small" @click="addField(props.route.request)">添加请求字段</Button>
  </fieldset>
  <fieldset class="mapping">
    <legend>响应字段白名单</legend>
    <p>按 JSON 字段路径选择允许对外返回的数据，支持以点分隔的嵌套路径。</p>
    <div v-for="(field, i) in props.route.response" :key="i" class="map-row">
      <label
        >来源<input v-model="field.from" aria-label="响应字段来源" placeholder="result.id" required
      /></label>
      <label>公开字段<input v-model="field.to" aria-label="响应字段目标" placeholder="id" required /></label>
      <Button type="text" status="danger" @click="props.route.response.splice(i, 1)">移除</Button>
    </div>
    <Button size="small" @click="addField(props.route.response)">添加响应字段</Button>
  </fieldset>
  <fieldset class="mapping">
    <legend>错误映射</legend>
    <p>按上游 HTTP 状态映射公开状态、错误码和消息。</p>
    <div v-for="(rule, i) in props.route.errors" :key="i" class="map-row">
      <label
        >上游状态<input v-model.number="rule.upstream_status" type="number" min="400" max="599" required
      /></label>
      <label>公开状态<input v-model.number="rule.status" type="number" min="400" max="599" required /></label>
      <label>错误码<input v-model="rule.code" required pattern="[A-Z][A-Z0-9_]{1,63}" /></label>
      <label>消息<input v-model="rule.message" required maxlength="200" /></label>
      <Button type="text" status="danger" @click="props.route.errors.splice(i, 1)">移除</Button>
    </div>
    <Button
      size="small"
      @click="props.route.errors.push({ upstream_status: 400, status: 400, code: '', message: '' })"
      >添加错误映射</Button
    >
  </fieldset>
</template>

<style scoped>
.mapping :deep(p) {
  color: #66766e;
  font-size: 12px;
  line-height: 1.6;
  margin-block: 4px 10px;
}
.map-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(92px, 1fr));
  gap: 6px 10px;
  align-items: end;
  margin-bottom: 11px;
}
.checkbox-label {
  display: flex;
  align-items: center;
  align-self: center;
}
</style>
