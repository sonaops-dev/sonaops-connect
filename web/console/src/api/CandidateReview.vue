<script setup lang="ts">
import {ref} from 'vue'
import {Button, Textarea, Tag} from '@arco-design/web-vue'
import {t} from '../../../shared/src/locale'
import type {ReviewablePlan} from '../../../shared/src/api'
import {useAction} from '../../../shared/src/pageData'
import {admin} from '../consoleAPI'
const props=defineProps<{plan:ReviewablePlan}>()
const revision=defineModel<string>()
const samples=ref<Record<string,string>>({})
const results=ref<Record<string,{passed:boolean;actual?:unknown;validation?:string}>>({})
const {busy,error,run}=useAction()
function sampleChanged(api:string) {revision.value=undefined;delete results.value[api]}
function test(api:string) {
  revision.value=undefined
  return run(async()=>{
    const sample=JSON.parse(samples.value[api] || '')
    if(!sample || typeof sample!=='object' || Array.isArray(sample))throw new Error(t('review.inputRequired'))
    results.value[api]=await admin.send('change-sets/'+props.plan.id+'/test','POST',{...sample,api_id:api})
  })
}
function review() {
  return run(async()=>{
    const response=await admin.send<{revision:string}>('change-sets/'+props.plan.id+'/review','POST',{revision:props.plan.revision})
    revision.value=response.revision
  })
}
</script>
<template>
  <section class="candidate-review">
    <h3>{{ t('review.title') }}</h3>
    <p>{{ t('review.help') }}</p>
    <fieldset v-for="candidate in plan.candidates" :key="candidate.api_id" class="candidate-review">
      <legend>{{ candidate.name }}</legend>
      <details><summary>{{ t('review.definition') }}</summary><pre class="code-block">{{ JSON.stringify(candidate.definition,null,2) }}</pre></details>
      <label>{{ t('review.sample') }}<Textarea v-model="samples[candidate.api_id]" :aria-label="t('review.sampleFor',{name:candidate.name})" placeholder='{"input":{"path":{},"query":{},"headers":{}},"fixture":{"status":200,"body":{}},"expected":{"status":200,"code":"OK","data":{}},"expected_upstream":{"path":{},"query":{},"headers":{},"has_body":false}}' :auto-size="{minRows:6}" :textarea-attrs="{spellcheck:false}" @input="sampleChanged(candidate.api_id)" /></label>
      <Button :loading="busy" :disabled="!samples[candidate.api_id]?.trim()" @click="test(candidate.api_id)">{{ t('review.test') }}</Button>
      <template v-if="results[candidate.api_id]">
        <Tag :color="results[candidate.api_id].passed ? 'green' : 'red'">{{ results[candidate.api_id].passed ? t('evidence.passed') : t('evidence.failed') }}</Tag>
        <p v-if="results[candidate.api_id].validation" class="error-notice">{{ results[candidate.api_id].validation }}</p>
        <details><summary>{{ t('review.actual') }}</summary><pre class="code-block">{{ JSON.stringify(results[candidate.api_id].actual,null,2) }}</pre></details>
      </template>
    </fieldset>
    <p v-if="error" class="error-notice" role="alert">{{ error }}</p>
    <p v-if="revision">{{ t('review.confirmed') }}</p>
    <Button :loading="busy" :disabled="!!revision || plan.candidates.some(api=>!results[api.api_id]?.passed)" @click="review">{{ t('review.confirm') }}</Button>
  </section>
</template>
<style scoped>.candidate-review{display:grid;gap:12px}</style>
