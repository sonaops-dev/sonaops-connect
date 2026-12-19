<script setup lang="ts">
import { computed, ref } from 'vue'
import { Input } from '@arco-design/web-vue'
import { t } from '../../../shared/src/locale'
import type { Source, Projection, Expression } from '../../../shared/src/api'

type Edge = { id: number; target: string; source?: Source; projection?: Projection; issue?: string }
const props = defineProps<{ edges: Edge[]; active?: number }>()
const emit = defineEmits<{ select: [id: number] }>()
const search = ref('')
function aliases(expr?: Expression) {
  return Object.entries(expr?.inputs ?? {}).map(([name, input]) => [input.ref || '…', name, 'CEL'])
}
function branches(src: Source): string[][] {
  let paths: string[][]
  switch (src.kind) {
    case 'concat':
      paths = (src.parts ?? []).flatMap((part, i) =>
        branches(part).map((path) => [...path, t('flow.part', { index: i + 1 })]),
      )
      break
    case 'expression':
      paths = aliases(src.expression)
      break
    case 'fixed':
      paths = [[t('sourceEditor.fixedJsonValue')]]
      break
    case 'credential':
      paths = [[t('sourceEditor.upstreamIdentity')]]
      break
    default:
      paths = [[src.ref || '…']]
  }
  if (!paths.length) paths = [['…']]
  return src.conversion ? paths.map((path) => [...path, src.conversion!.kind]) : paths
}
function project(p: Projection) {
  const paths = p.expression ? aliases(p.expression) : [[p.from || '$']]
  if (p.conversion) for (const path of paths) path.push(p.conversion.kind)
  if (p.when) {
    const condition = p.when.expression ? aliases(p.when.expression) : [[p.when.path || '$']]
    paths.push(...condition.map((path) => [...path, t('flow.when')]))
  }
  return paths
}
const visible = computed(() => {
  const needle = search.value.trim().toLowerCase()
  return props.edges
    .map((edge) => ({
      ...edge,
      paths: edge.source ? branches(edge.source) : project(edge.projection!),
    }))
    .filter((edge) =>
      [edge.target, ...edge.paths.flat()].some((field) => field.toLowerCase().includes(needle)),
    )
})
</script>
<template>
  <details
    v-if="edges.length"
    class="flow"
  >
    <summary>{{ t('flow.title', { count: edges.length }) }}</summary>
    <Input
      v-model="search"
      allow-clear
      :placeholder="t('flow.search')"
      :aria-label="t('flow.search')"
    />
    <p v-if="!visible.length">{{ t('flow.none') }}</p>
    <div class="edges">
      <button
        v-for="edge in visible"
        :key="edge.id"
        type="button"
        :aria-pressed="edge.id === active"
        @click="emit('select', edge.id)"
      >
        <span class="sources"
          ><span
            v-for="(path, i) in edge.paths"
            :key="i"
            class="branch"
            ><template
              v-for="(step, n) in path"
              :key="n"
              ><span
                v-if="n"
                aria-hidden="true"
                >→</span
              ><code>{{ step }}</code></template
            ></span
          ></span
        >
        <span aria-hidden="true">→</span>
        <span
          ><code>{{ edge.target || '…' }}</code
          ><small v-if="edge.issue">{{ edge.issue }}</small></span
        >
      </button>
    </div>
  </details>
</template>
<style scoped>
.flow {
  min-width: 0;
  grid-column: 1/-1;
}
summary {
  cursor: pointer;
  line-height: 32px;
  color: rgb(var(--primary-6));
}
.edges {
  max-height: 36vh;
  overflow: auto;
}
button {
  display: grid;
  grid-template-columns: minmax(0, 2fr) auto minmax(0, 1fr);
  gap: 10px;
  align-items: center;
  padding: 10px;
  width: 100%;
  text-align: start;
  cursor: pointer;
  border: 0;
  border-bottom: 1px solid var(--color-border-2);
  color: var(--color-text-1);
  background: transparent;
  overflow-wrap: anywhere;
}
button:hover,
button[aria-pressed='true'] {
  background: var(--color-primary-light-1);
}
.sources {
  display: grid;
  gap: 6px;
  border-right: 1px solid var(--color-border-3);
  padding-right: 8px;
}
.branch {
  display: flex;
  gap: 6px;
  align-items: center;
  flex-wrap: wrap;
}
code {
  padding: 3px 5px;
  background: var(--color-fill-2);
  border-radius: 4px;
}
small {
  display: block;
  color: rgb(var(--danger-6));
  margin-top: 6px;
}
</style>
