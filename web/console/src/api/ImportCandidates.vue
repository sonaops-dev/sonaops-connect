<script setup lang="ts">
import { ref } from 'vue'
import { Button, Select, Textarea } from '@arco-design/web-vue'
import PageView from '../../../shared/src/PageView.vue'
import type { APIRoute } from '../../../shared/src/api'
import { useAction } from '../../../shared/src/pageData'
import { admin } from '../consoleAPI'
import type { Group, Upstream } from '../consoleAPI'

defineProps<{ groups: Group[]; upstreams: Upstream[] }>()
const emit = defineEmits<{ close: []; review: [route: APIRoute, warnings: string[]] }>()
const draft = ref({ group_id: '', upstream_id: '', format: 'openapi', document: '' })
const candidates = ref<{ route: APIRoute; warnings: string[] }[] | null>(null)
const { busy, error, run } = useAction()

async function readDocument(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  try {
    if (file.size > 512 * 1024) throw new Error('Use a file of 512 KB or less.')
    draft.value.document = await file.text()
    error.value = ''
  } catch (err) {
    error.value = err instanceof Error ? err.message : 'The document could not be read.'
  }
}

function preview() {
  if (!draft.value.group_id || !draft.value.upstream_id) {
    error.value = 'Select an API group and upstream before previewing.'
    return
  }
  return run(async () => {
    candidates.value = (await admin.send<{ candidates: { route: APIRoute; warnings: string[] }[] }>('import', 'POST', draft.value)).candidates
  })
}
</script>

<template>
  <PageView title="Import an API contract" description="Review extracted operations and schemas before saving individual drafts.">
    <template #actions><Button @click="emit('close')">Back to APIs</Button></template>
    <section class="panel padded">
      <form class="dialog-form" @submit.prevent="preview">
        <div class="form-grid">
          <div style="display: grid; gap: 6px; font-size: 13px"><span>Format</span><Select v-model="draft.format" aria-label="Format" :options="[{label: 'OpenAPI (YAML or JSON)', value: 'openapi'}, {label: 'JSON request / response example', value: 'json'}]" /></div>
          <div style="display: grid; gap: 6px; font-size: 13px"><span>API group</span><Select v-model="draft.group_id" aria-label="API group" placeholder="Select group" :options="groups.map(group => ({label: group.name, value: group.id}))" /></div>
          <div style="display: grid; gap: 6px; font-size: 13px"><span>Upstream</span><Select v-model="draft.upstream_id" aria-label="Upstream" placeholder="Select upstream" :options="upstreams.filter(row => row.enabled).map(upstream => ({label: upstream.name, value: upstream.id}))" /></div>
          <label>Choose file<input type="file" accept=".yaml,.yml,.json" @change="readDocument" /></label>
        </div>
        <label>
          Source document
          <Textarea v-model="draft.document" :textarea-attrs="{ rows: 10, required: true, spellcheck: false, 'aria-label': 'Source document' }" />
          <small v-if="draft.format === 'json'">Use request or response objects and provide a public method and /api/ path if known.</small>
        </label>
        <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
        <div><Button type="primary" html-type="submit" :loading="busy">Preview import</Button></div>
      </form>
    </section>
    <section v-if="candidates" class="panel padded">
      <h2>Import candidates</h2>
      <p v-if="!candidates.length">The document did not have supported operations.</p>
      <div v-for="(candidate, index) in candidates" :key="index" class="candidate">
        <div class="action-row">
          <strong>{{ candidate.route.name }}</strong>
          <code>{{ candidate.route.method }} {{ candidate.route.path }}</code>
          <Button type="text" @click="emit('review', candidate.route, candidate.warnings ?? [])">Review draft</Button>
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
