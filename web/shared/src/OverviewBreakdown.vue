<script setup lang="ts">
import { computed } from 'vue'
import { locale } from './locale'
import { colors, rate, type Bucket } from './overview'

const props = defineProps<{
  bucket: Bucket
  groups: Record<keyof typeof colors, string>
  percent: boolean
}>()
const zh = computed(() => locale.value === 'zh-CN')
const segments = computed(() => {
  const b = props.bucket
  let offset = 0
  return (Object.keys(colors) as (keyof typeof colors)[]).map((key) => {
    const width = (100 * b[key]) / b.total
    const segment = { key, width, offset, color: colors[key] }
    offset += width
    return segment
  })
})
</script>

<template>
  <div class="breakdown">
    <div class="ring">
      <svg
        aria-hidden="true"
        viewBox="0 0 100 100"
      >
        <circle
          v-for="part in segments"
          :key="part.key"
          cx="50"
          cy="50"
          r="42"
          fill="none"
          stroke-width="14"
          transform="rotate(-90 50 50)"
          pathLength="100"
          :stroke="part.color"
          :stroke-dasharray="part.width + ' 100'"
          :stroke-dashoffset="-part.offset"
        />
      </svg>
      <span>{{
        percent ? rate(bucket.success, bucket.total) : bucket.total.toLocaleString(locale)
      }}</span>
      <small>{{ percent ? (zh ? '成功率' : 'Success rate') : zh ? '请求量' : 'Requests' }}</small>
    </div>
    <dl>
      <div
        v-for="part in segments"
        :key="part.key"
        :style="{ '--series': part.color }"
      >
        <dt>{{ groups[part.key] }}</dt>
        <dd>
          <i aria-hidden="true"><span :style="{ width: part.width + '%' }" /></i>
          <span>{{ bucket[part.key].toLocaleString(locale) }}</span>
          <span>{{ rate(bucket[part.key], bucket.total) }}</span>
        </dd>
      </div>
    </dl>
  </div>
</template>

<style scoped>
.breakdown {
  display: grid;
  grid-template-columns: 34% 1fr;
  align-items: center;
  gap: 4%;
  padding: 8px 4% 8px 0;
}
.ring {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  justify-self: center;
  width: clamp(146px, 26cqw, 190px);
  aspect-ratio: 1;
  color: var(--color-text-1);
  font-size: 20px;
  line-height: 28px;
  overflow-wrap: anywhere;
  text-align: center;
}
.ring span {
  max-width: 66%;
}
.ring svg {
  position: absolute;
  inset: 0;
  width: 100%;
}
small,
dt,
dd span:last-child {
  color: var(--color-text-2);
}
dl,
dd {
  margin: 0;
  display: grid;
  align-items: center;
}
dl {
  grid-template-columns: auto minmax(0, 1fr) auto auto;
  gap: 16px;
  overflow-wrap: anywhere;
}
dl > div,
dd {
  display: grid;
  grid-template-columns: subgrid;
  grid-column: 1/-1;
  align-items: center;
}
dt {
  display: flex;
  gap: 8px;
  align-items: center;
  line-height: 22px;
}
dt::before {
  content: '';
  width: 9px;
  height: 9px;
  flex: none;
  border-radius: 3px;
  background: var(--series);
}
dd {
  grid-column: 2/-1;
  text-align: right;
}
i,
i span {
  display: block;
  height: 7px;
  border-radius: 4px;
  background: var(--color-fill-2);
}
i span {
  background: var(--series);
}
@container bucket (max-width: 520px) {
  .breakdown {
    grid-template-columns: 1fr;
    padding: 0;
    gap: 12px;
  }
  .ring {
    width: 146px;
  }
  dl {
    gap: 8px;
  }
}
</style>
