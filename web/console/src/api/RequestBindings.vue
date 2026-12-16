<script setup lang="ts">
import { Button, Input } from '@arco-design/web-vue'
import { computed } from 'vue'
import { t } from '../../../shared/src/locale'
import type { APIRoute } from '../../../shared/src/api'
import SourceEditor from './SourceEditor.vue'
import { matchBindings, missingUpstreamTargets, requestPaths } from './editor'

const props = defineProps<{ route: APIRoute }>()
const publicPaths = computed(() => requestPaths(props.route.public_request))
const upstreamPaths = computed(() => requestPaths(props.route.upstream_request))
const missingBindings = computed(() =>
  missingUpstreamTargets(
    props.route.upstream_request,
    new Set(props.route.bindings.map((binding) => binding.target)),
  ),
)
</script>

<template>
  <section
    id="api-bindings"
    class="panel padded editor-section"
  >
    <h2>{{ t('routeForm.requestBindings') }}</h2>
    <Button @click="matchBindings(route)">{{ t('workspace.matchBindings') }}</Button>
    <p>{{ t('routeForm.targetDeclaredFieldsWithPathIdQueryId') }}</p>
    <div
      v-if="missingBindings.length"
      role="status"
      class="editor-section"
    >
      <p>{{ t('routeForm.addBindingsForRequiredUpstreamFields') }}</p>
      <div
        v-for="field in missingBindings"
        :key="field"
        class="action-row"
      >
        <code>{{ field }}</code>
        <Button
          v-if="upstreamPaths.includes(field)"
          type="text"
          @click="route.bindings.push({ target: field, source: { kind: 'public' } })"
          >{{ t('routeForm.bind') }} {{ field }}</Button
        >
      </div>
    </div>
    <datalist id="api-upstream-fields">
      <option
        v-for="path in upstreamPaths"
        :key="path"
        :value="path"
      />
    </datalist>
    <datalist id="api-public-fields">
      <option
        v-for="path in publicPaths"
        :key="path"
        :value="path"
      />
    </datalist>
    <fieldset
      v-for="(binding, index) in route.bindings"
      :key="index"
      class="editor-section"
    >
      <legend>{{ t('routeForm.binding') }} {{ index + 1 }}</legend>
      <div class="binding-columns">
        <label
          >{{ t('routeForm.upstreamTarget')
          }}<Input
            v-model.trim="binding.target"
            :input-attrs="{
              list: 'api-upstream-fields',
              'aria-label': t('routeForm.bindingTarget'),
              required: true,
            }"
            placeholder="body.field"
        /></label>
        <SourceEditor
          :source="binding.source"
          field-list="api-public-fields"
        />
      </div>
      <Button
        type="text"
        status="danger"
        @click="route.bindings.splice(index, 1)"
        >{{ t('routeForm.removeBinding') }}</Button
      >
    </fieldset>
    <Button
      size="small"
      @click="route.bindings.push({ target: '', source: { kind: 'public' } })"
      >{{ t('routeForm.addBinding') }}</Button
    >
  </section>
</template>

<style scoped>
.editor-section {
  display: grid;
  gap: 12px;
  scroll-margin-top: 64px;
}
.editor-section > .arco-btn {
  justify-self: start;
}
.binding-columns {
  display: grid;
  grid-template-columns: minmax(180px, 1fr) minmax(0, 2fr);
  gap: 16px;
  align-items: start;
}
@media (max-width: 980px) {
  .binding-columns {
    grid-template-columns: 1fr;
  }
}
.editor-section :deep(.named-row) {
  display: flex;
  align-items: end;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
