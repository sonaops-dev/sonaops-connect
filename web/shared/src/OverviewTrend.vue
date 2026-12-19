<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, RadioGroup, Radio } from '@arco-design/web-vue'
import { locale, t } from './locale'
import { colors, rate, type Traffic, type Bucket } from './overview'
import type { createChart } from './overviewChart'
const props = defineProps<{ data: Traffic }>()
const zh = computed(() => locale.value === 'zh-CN')
const mode = ref<'volume' | 'success' | 'http' | 'stream'>('volume')
const chartEl = ref<HTMLDivElement>()
const retry = ref(0),
  failed = ref(false)
const sampleCount = computed(() =>
  mode.value === 'http' || mode.value === 'stream'
    ? props.data[mode.value].count
    : props.data.total,
)
function samples(b: Bucket) {
  const k = mode.value
  return k === 'http' || k === 'stream' ? b[k].count : b.total
}
const active = computed(() => props.data.buckets.filter((b) => samples(b) > 0))
const timeline = ref(false)
const compact = computed(() => active.value.length <= 2 && !timeline.value)
const percentiles = ['p50_ms', 'p95_ms', 'p99_ms'] as const
watch(
  () => props.data.buckets.length,
  () => {
    timeline.value = false
  },
)
const groups = computed(() => ({
  success: zh.value ? '成功' : 'Success',
  rejected: zh.value ? '拒绝' : 'Rejected',
  canceled: zh.value ? '客户端中断' : 'Canceled',
  errors: zh.value ? '系统异常' : 'System errors',
}))
function retryChart() {
  failed.value = false
  retry.value++
}
function label(iso: string, long = false) {
  return new Date(iso)
    .toISOString()
    .slice(long || props.data.buckets.length === 28 ? 5 : 11, 16)
    .replace('T', ' ')
}
function details(b: Bucket) {
  const prefix =
    [b.from, b.to]
      .map((value) => new Date(value).toISOString().slice(5, 23).replace('T', ' '))
      .join(' – ') + ' UTC'
  const lines = [prefix]
  const kind = mode.value
  if (kind === 'volume') {
    lines.push((zh.value ? '请求总量 ' : 'Total ') + b.total)
    for (const k of Object.keys(groups.value) as (keyof typeof colors)[])
      lines.push(groups.value[k] + '  ' + b[k])
  } else if (kind === 'success')
    lines.push(
      (zh.value ? '成功率 ' : 'Success ') +
        rate(b.success, b.total) +
        '  (' +
        b.success +
        '/' +
        b.total +
        ')',
    )
  else {
    lines.push((zh.value ? '样本 ' : 'Samples ') + b[kind].count)
    for (const p of percentiles)
      lines.push(
        p.slice(0, 3).toUpperCase() + '  ' + (b[kind][p] === null ? '-' : b[kind][p] + ' ms'),
      )
  }
  return lines.join('\n')
}
let chart: ReturnType<typeof createChart> | undefined
const cursor = ref(0)
function move(delta: number) {
  cursor.value = Math.max(0, Math.min(props.data.buckets.length - 1, cursor.value + delta))
  chart?.dispatchAction({ type: 'showTip', seriesIndex: 0, dataIndex: cursor.value })
}
function draw() {
  const el = chartEl.value
  if (!chart || !el) return
  const { buckets } = props.data
  const style = getComputedStyle(el)
  const color = style.getPropertyValue('--color-text-2')
  const border = style.getPropertyValue('--color-border-2')
  const kind = mode.value
  const percent = kind === 'success'
  const series =
    kind === 'volume'
      ? (Object.keys(colors) as (keyof typeof colors)[]).map((k) => ({
          name: groups.value[k],
          type: 'bar',
          stack: 'requests',
          barMaxWidth: 26,
          color: colors[k],
          data: buckets.map((b) => b[k]),
        }))
      : percent
        ? [
            {
              type: 'line',
              name: zh.value ? '成功率' : 'Success rate',
              color: colors.success,
              data: buckets.map((b) => (b.total ? (b.success / b.total) * 100 : null)),
            },
          ]
        : percentiles.map((p, i) => ({
            type: 'line',
            name: p.slice(0, 3).toUpperCase(),
            color: ['#14C9C9', '#165DFF', '#9B62F6'][i],
            data: buckets.map((b) => b[kind][p]),
          }))
  chart.setOption(
    {
      animation: false,
      series: series.map((item) => ({ ...item, cursor: 'default' })),
      grid: { left: 4, right: 12, top: 12, bottom: 40, containLabel: true },
      legend: {
        show: !percent,
        bottom: 0,
        type: 'scroll',
        itemWidth: 10,
        itemHeight: 8,
        textStyle: { color },
      },
      xAxis: {
        type: 'category',
        data: buckets.map((b) => label(b.from)),
        axisLabel: { color, hideOverlap: true },
        axisTick: { show: false },
        axisLine: { lineStyle: { color: border } },
      },
      yAxis: {
        type: 'value',
        splitNumber: 4,
        max: percent ? 100 : undefined,
        minInterval: kind === 'volume' ? 1 : undefined,
        axisLabel: {
          color,
          formatter: percent ? '{value}%' : kind === 'volume' ? '{value}' : '{value} ms',
        },
        splitLine: { lineStyle: { color: border } },
      },
      tooltip: {
        trigger: 'axis',
        renderMode: 'richText',
        confine: true,
        formatter: (rows: { dataIndex: number }[]) =>
          rows[0] ? details(buckets[rows[0].dataIndex]) : '',
      },
    },
    true,
  )
}
watch(
  [() => props.data, mode, locale],
  () => {
    cursor.value = 0
    draw()
  },
  { flush: 'post' },
)
watch(
  [chartEl, retry],
  async ([el], _, cleanup) => {
    if (!el) return
    let disposed = false
    let resize: ResizeObserver | undefined
    const theme = new MutationObserver(draw)
    cleanup(() => {
      disposed = true
      resize?.disconnect()
      theme.disconnect()
      chart?.dispose()
      chart = undefined
    })
    try {
      const { createChart } = await import('./overviewChart')
      if (disposed) return
      chart = createChart(el)
      theme.observe(document.body, { attributes: true, attributeFilter: ['arco-theme'] })
      resize = new ResizeObserver(() => chart?.resize())
      resize.observe(el)
      draw()
    } catch {
      if (!disposed) failed.value = true
    }
  },
  { flush: 'post' },
)
watch(
  () => props.data.stream_total,
  (n) => {
    if (!n && mode.value === 'stream') mode.value = 'volume'
  },
)
</script>
<template>
  <section class="trend">
    <header>
      <h2>
        {{
          compact && sampleCount
            ? zh
              ? '活跃时段'
              : 'Active intervals'
            : zh
              ? '请求趋势'
              : 'Request trends'
        }}
      </h2>
      <RadioGroup
        class="dimensions"
        v-if="data.total"
        v-model="mode"
        type="button"
        size="small"
      >
        <Radio value="volume">{{ zh ? '请求量' : 'Volume' }}</Radio
        ><Radio value="success">{{ zh ? '成功率' : 'Success' }}</Radio>
        <Radio value="http">{{ zh ? 'HTTP 耗时' : 'HTTP latency' }}</Radio>
        <Radio
          v-if="data.stream_total"
          value="stream"
          >{{ zh ? '首事件' : 'First event' }}</Radio
        >
      </RadioGroup>
    </header>
    <div
      v-if="!data.total"
      class="empty"
    >
      <slot name="empty">{{
        zh ? '此时段没有请求，试试更长的时间范围。' : 'No requests. Try a longer range.'
      }}</slot>
    </div>
    <template v-else>
      <div class="caption">
        <span v-if="compact"
          >{{ zh ? '有样本的时段' : 'Intervals with samples' }} · {{ active.length }} /
          {{ data.buckets.length }} · UTC</span
        >
        <span v-else>{{ label(data.from, true) }} – {{ label(data.to, true) }} UTC</span>
        <Button
          type="text"
          size="mini"
          v-if="sampleCount && active.length <= 2"
          @click="timeline = !timeline"
        >
          {{
            compact
              ? zh
                ? '查看完整趋势'
                : 'Full timeline'
              : zh
                ? '只看活跃时段'
                : 'Active intervals'
          }}
        </Button>
        <span v-if="mode === 'http' || mode === 'stream'"
          >{{ sampleCount }} {{ zh ? '个样本' : 'samples' }}</span
        >
        <span v-if="data.stream_total">{{ zh ? '流式' : 'Streams' }} {{ data.stream_total }}</span>
        <span v-if="data.websocket.count">WebSocket {{ data.websocket.count }}</span>
      </div>
      <div
        v-if="!sampleCount"
        class="empty"
      >
        {{ zh ? '此时段没有可用的耗时样本。' : 'No latency samples for this period.' }}
      </div>
      <template v-else-if="compact">
        <div
          v-for="b in active"
          :key="b.from"
          class="bucket"
        >
          <div class="interval">
            {{ label(b.from, true) }} – {{ label(b.to, b.from.slice(0, 10) !== b.to.slice(0, 10)) }}
            <strong
              >{{ samples(b).toLocaleString(locale) }}
              {{
                mode === 'http' || mode === 'stream'
                  ? zh
                    ? '个样本'
                    : 'samples'
                  : zh
                    ? '次请求'
                    : 'requests'
              }}</strong
            >
          </div>
          <template v-if="mode === 'volume' || mode === 'success'">
            <div
              class="distribution"
              aria-hidden="true"
            >
              <i
                v-for="(color, key) in colors"
                :key="key"
                :style="{ width: (100 * b[key]) / b.total + '%', background: color }"
              />
            </div>
            <div class="legend">
              <span
                v-for="(color, key) in colors"
                :key="key"
              >
                <i :style="{ background: color }" />{{ groups[key] }}
                <strong>{{
                  mode === 'volume' ? b[key].toLocaleString(locale) : rate(b[key], b.total)
                }}</strong>
              </span>
            </div>
          </template>
          <div
            v-else
            class="legend"
          >
            <span
              v-for="p in percentiles"
              :key="p"
            >
              {{ p.slice(0, 3).toUpperCase() }}
              <strong>{{ b[mode][p] === null ? '-' : b[mode][p] + ' ms' }}</strong>
            </span>
          </div>
        </div>
      </template>
      <div
        v-else-if="failed"
        class="empty"
      >
        {{ zh ? '图表加载失败' : 'Chart unavailable'
        }}<Button @click="retryChart">{{ t('pageView.retryPage') }}</Button>
      </div>
      <div
        v-else
        ref="chartEl"
        class="chart"
        :class="{ sparse: active.length <= 2 }"
        tabindex="0"
        role="group"
        :aria-label="
          zh
            ? '使用左右方向键浏览各时段数据'
            : 'Use the left and right arrow keys to browse intervals.'
        "
        @focus="move(0)"
        @keydown.left.prevent="move(-1)"
        @keydown.right.prevent="move(1)"
        @blur="chart?.dispatchAction({ type: 'hideTip' })"
      ></div>
      <span
        v-if="!compact && sampleCount && !failed"
        class="visually-hidden"
        aria-live="polite"
        >{{ data.buckets[cursor] ? details(data.buckets[cursor]) : '' }}</span
      >
    </template>
  </section>
</template>
<style scoped>
.trend {
  border-radius: var(--overview-radius);
  min-width: 0;
  background: var(--color-bg-2);
  padding: var(--overview-padding);
  display: flex;
  flex-direction: column;
  gap: var(--overview-gap);
}
header,
.caption {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
header {
  justify-content: space-between;
}
h2 {
  font-size: 14px;
  line-height: 24px;
  font-weight: 500;
  margin: 0;
}
.caption,
.empty {
  color: var(--color-text-2);
}
.caption {
  font-size: 12px;
}
.bucket {
  font-variant-numeric: tabular-nums;
}
.bucket strong {
  font-weight: 500;
  color: var(--color-text-1);
}
.bucket .interval,
.legend,
.legend span {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.bucket .interval {
  justify-content: space-between;
  width: 100%;
}
.distribution {
  display: flex;
  height: 12px;
  overflow: hidden;
  border-radius: 4px;
  margin: 8px 0;
}
.legend {
  column-gap: 24px;
}
.legend i {
  width: 9px;
  height: 9px;
  border-radius: 3px;
}
.chart {
  height: 232px;
  min-width: 0;
}
.sparse {
  height: 200px;
}
.empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  justify-content: center;
  align-items: center;
  gap: var(--overview-gap);
  padding-block: 24px;
}
.dimensions {
  max-width: 100%;
  flex-wrap: wrap;
}
</style>
