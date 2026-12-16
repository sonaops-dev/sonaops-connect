<script setup lang="ts">
import { t } from '../../../shared/src/locale'
import { ref } from 'vue'
import { Button, Select, Textarea } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
import type { Group, UpstreamChoice } from '../consoleAPI'

defineProps<{ groups: Group[]; upstreams: UpstreamChoice[] }>()
const emit = defineEmits<{ close: []; review: [route: APIRoute, warnings: string[]] }>()
const draft = ref({ group_id: '', upstream_id: '', format: 'openapi', document: '' })
const candidates = ref<{ route: APIRoute; warnings: string[] }[] | null>(null)
const { busy, error, run } = useAction()

async function readDocument(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  try {
    if (file.size > 512 * 1024) throw new Error(t('importCandidates.useAFileOf512KbOrLess'))
    draft.value.document = await file.text()
    error.value = ''
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('importCandidates.theDocumentCouldNotBeRead')
  }
}

function preview() {
  if (!draft.value.group_id || !draft.value.upstream_id) {
    error.value = t('importCandidates.selectAnApiGroupAndUpstreamBeforePreviewing')
    return
  }
  return run(async () => {
    candidates.value = (await admin.send<{ candidates: { route: APIRoute; warnings: string[] }[] }>('import', 'POST', draft.value)).candidates
  })
}
</script>

<template>
  <PageView :title="t('importCandidates.importAnApiContract')" :description="t('importCandidates.reviewExtractedOperationsAndSchemasBeforeSavingIndividual')">
    <template #actions><Button @click="emit('close')">{{ t('importCandidates.backToApis') }}</Button></template>
    <section class="panel padded">
      <form class="dialog-form" @submit.prevent="preview">
        <div class="form-grid">
          <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('importCandidates.format') }}</span><Select v-model="draft.format" :aria-label="t('importCandidates.format')" :options="[{label: t('importCandidates.openapiYamlOrJson'), value: 'openapi'}, {label: t('importCandidates.jsonRequestResponseExample'), value: 'json'}]" /></div>
          <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('routeForm.apiGroup') }}</span><Select v-model="draft.group_id" :aria-label="t('routeForm.apiGroup')" :placeholder="t('routeForm.selectGroup')" :options="groups.map(group => ({label: group.name, value: group.id}))" /></div>
          <div style="display: grid; gap: 6px; font-size: 13px"><span>{{ t('routeForm.upstream') }}</span><Select v-model="draft.upstream_id" :aria-label="t('routeForm.upstream')" :placeholder="t('routeForm.selectUpstream')" :options="upstreams.filter(row => row.enabled).map(upstream => ({label: upstream.name, value: upstream.id}))" /></div>
          <label>{{ t('importCandidates.chooseFile') }}<input type="file" accept=".yaml,.yml,.json" @change="readDocument" /></label>
        </div>
        <label>
          {{ t('importCandidates.sourceDocument') }}
          <Textarea v-model="draft.document" :placeholder="t('importCandidates.pasteAnOpenapiDocumentOrJsonExample')" :textarea-attrs="{ rows: 10, required: true, spellcheck: false, 'aria-label': t('importCandidates.sourceDocument') }" />
          <small v-if="draft.format === 'json'">{{ t('importCandidates.useRequestOrResponseObjectsAndProvideA') }}</small>
        </label>
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <div><Button type="primary" html-type="submit" :loading="busy">{{ t('importCandidates.previewImport') }}</Button></div>
      </form>
    </section>
    <section v-if="candidates" class="panel padded">
      <h2>{{ t('importCandidates.importCandidates') }}</h2>
      <p v-if="!candidates.length">{{ t('importCandidates.theDocumentDidNotHaveSupportedOperations') }}</p>
      <div v-for="(candidate, index) in candidates" :key="index" class="candidate">
        <div class="action-row">
          <strong>{{ candidate.route.name }}</strong>
          <code>{{ candidate.route.method }} {{ candidate.route.path }}</code>
          <Button type="text" @click="emit('review', candidate.route, candidate.warnings ?? [])">{{ t('importCandidates.reviewDraft') }}</Button>
        </div>
        <ul v-if="candidate.warnings?.length">
          <li v-for="warning in candidate.warnings" :key="warning">{{ warning }}</li>
        </ul>
      </div>
    </section>
  </PageView>
</template>

<style scoped>
.candidate {
  padding-block: 10px;
  border-bottom: 1px solid var(--line);
}
.candidate ul {
  padding-inline-start: 25px;
}
</style>
