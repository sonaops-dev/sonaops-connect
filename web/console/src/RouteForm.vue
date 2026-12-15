<script setup lang="ts">
import { Button } from '@arco-design/web-vue'
import OptionalNumber from '../../shared/src/OptionalNumber.vue'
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
    <label>API Name<input v-model="props.route.name" required maxlength="120" /></label>
    <label
      >API group<select v-model="props.route.group_id" required>
        <option value="" disabled>Select group</option>
        <option v-for="row in groups" :key="row.id" :value="row.id">{{ row.name }}</option>
      </select></label
    >
    <label
      >Public method<select v-model="props.route.method">
        <option v-for="method in methods" :key="method">{{ method }}</option>
      </select></label
    >
    <label>Public path<input v-model="props.route.path" placeholder="/openapi/…" required /></label>
    <label
      >Upstream<select v-model="props.route.upstream_id" required aria-label="Upstream">
        <option value="" disabled>Select upstream</option>
        <option v-for="row in upstreams" :key="row.id" :value="row.id" :disabled="!row.enabled">
          {{ row.name }}
        </option>
      </select></label
    >
    <label
      >Upstream method<select v-model="props.route.upstream_method">
        <option v-for="method in methods" :key="method">{{ method }}</option>
      </select></label
    >
    <label class="full"
      >Upstream path<input v-model="props.route.upstream_path" placeholder="/…" required
    /></label>
    <label class="full"
      >API description<textarea v-model="props.route.description" rows="2" maxlength="4000"></textarea>
    </label>
  </div>
  <details class="advanced-settings">
    <summary>Advanced settings</summary>
    <div class="form-grid">
      <label>Request timeout (ms)<OptionalNumber v-model="props.route.timeout_ms" :min="100" :max="10000" /></label>
      <label>Rate limit per application (requests/min)<OptionalNumber v-model="props.route.rate_per_minute" :min="1" :max="60000" /></label>
    </div>
  </details>
  <fieldset class="mapping">
    <legend>Request field mappings</legend>
    <p>Use path.field, query.field, or body.field. Upstream path parameters must be required.</p>
    <div v-for="(field, i) in props.route.request" :key="i" class="map-row">
      <label
        >Source<input v-model="field.from" aria-label="Request field source" placeholder="query.id" required
      /></label>
      <label>Destination<input v-model="field.to" aria-label="Request field destination" placeholder="body.id" required /></label>
      <label
        >Type<select v-model="field.type">
          <option :value="undefined">Keep type</option>
          <option v-for="type in types" :key="type">{{ type }}</option>
        </select></label
      >
      <label class="checkbox-label"><input v-model="field.required" type="checkbox" />Required</label>
      <Button type="text" status="danger" @click="props.route.request.splice(i, 1)">Remove</Button>
    </div>
    <Button size="small" @click="addField(props.route.request)">Add request field</Button>
  </fieldset>
  <fieldset class="mapping">
    <legend>Response fields</legend>
    <p>Choose which JSON fields to expose. Use dots to specify nested fields.</p>
    <div v-for="(field, i) in props.route.response" :key="i" class="map-row">
      <label
        >Source<input v-model="field.from" aria-label="Response field source" placeholder="result.id" required
      /></label>
      <label>Public field<input v-model="field.to" aria-label="Response field destination" placeholder="id" required /></label>
      <Button type="text" status="danger" @click="props.route.response.splice(i, 1)">Remove</Button>
    </div>
    <Button size="small" @click="addField(props.route.response)">Add response field</Button>
  </fieldset>
  <fieldset class="mapping">
    <legend>Error mappings</legend>
    <p>Map upstream HTTP statuses to public statuses, error codes, and messages.</p>
    <div v-for="(rule, i) in props.route.errors" :key="i" class="map-row">
      <label
        >Upstream status<input v-model.number="rule.upstream_status" type="number" min="400" max="599" required
      /></label>
      <label>Public status<input v-model.number="rule.status" type="number" min="400" max="599" required /></label>
      <label>Error code<input v-model="rule.code" required pattern="[A-Z][A-Z0-9_]{1,63}" /></label>
      <label>Message<input v-model="rule.message" required maxlength="200" /></label>
      <Button type="text" status="danger" @click="props.route.errors.splice(i, 1)">Remove</Button>
    </div>
    <Button
      size="small"
      @click="props.route.errors.push({ upstream_status: 400, status: 400, code: '', message: '' })"
      >Add error mapping</Button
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
