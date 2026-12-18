<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, RadioGroup, Radio } from '@arco-design/web-vue'
import { locale, t } from './locale'
import { colors, rate, type Traffic, type Bucket } from './overview'
import type { createChart } from './overviewChart'
const props = defineProps<{ data: Traffic; disabled?: boolean }>()
const emit = defineEmits<{ logs: [params: URLSearchParams] }>()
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
const active = computed(() => props.data.buckets.filter((b) => b.total > 0))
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
function open(bucket: Bucket, group?: string, protocol?: string) {
  if (props.disabled || !bucket.total) return
  const params = new URLSearchParams({ from: bucket.from, to: bucket.to })
  if (group) params.set('result_group', group)
  if (protocol) params.set('protocol', protocol)
  emit('logs', params)
}
function label(iso: string, long = false) {
  return iso.slice(long || props.data.buckets.length === 28 ? 5 : 11, 16).replace('T', ' ')
}
function details(b: Bucket) {
  const prefix = label(b.from, true) + ' – ' + label(b.to, true) + ' UTC'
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
  else
    for (const p of ['p50_ms', 'p95_ms', 'p99_ms'] as const)
      lines.push(
        p.slice(0, 3).toUpperCase() + '  ' + (b[kind][p] === null ? '—' : b[kind][p] + ' ms'),
      )
  return lines.join('\n')
}
let chart: ReturnType<typeof createChart> | undefined
const cursor = ref(0)
function move(delta: number) {
  cursor.value = Math.max(0, Math.min(props.data.buckets.length - 1, cursor.value + delta))
  chart?.dispatchAction({ type: 'showTip', seriesIndex: 0, dataIndex: cursor.value })
}
function drill(index: number, group?: string) {
  const b = props.data.buckets[index]
  if (b) open(b, group, ['stream', 'http'].includes(mode.value) ? mode.value : undefined)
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
          id: k,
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
        : (['p50_ms', 'p95_ms', 'p99_ms'] as const).map((p, i) => ({
            type: 'line',
            name: p.slice(0, 3).toUpperCase(),
            color: ['#14C9C9', '#165DFF', '#9B62F6'][i],
            data: buckets.map((b) => b[kind][p]),
          }))
  chart.setOption(
    {
      animation: false,
      series,
      grid: { left: 4, right: 12, top: 12, bottom: 40, containLabel: true },
      legend: {
        show: !percent,
        bottom: 0,
        type: 'scroll',
        itemWidth: 10,
        itemHeight: 8,
        textStyle: { color },
        selectedMode: false,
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
      chart.on('click', (event) =>
        drill(
          event.dataIndex,
          mode.value === 'volume' && Object.hasOwn(colors, String(event.seriesId))
            ? String(event.seriesId)
            : undefined,
        ),
      )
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
      <h2>{{ zh ? '请求趋势' : 'Request trends' }}</h2>
      <RadioGroup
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
        {{ label(data.from, true) }} – {{ label(data.to, true) }} UTC
        <span v-if="data.stream_total">{{ zh ? '流式' : 'Streams' }} {{ data.stream_total }}</span>
        <button
          v-if="data.websocket.count"
          :disabled="disabled"
          @click="open(data, undefined, 'websocket')"
        >
          WebSocket {{ data.websocket.count }}
        </button>
      </div>
      <div
        v-if="!sampleCount"
        class="empty"
      >
        {{ zh ? '此时段没有可用的耗时样本。' : 'No latency samples for this period.' }}
      </div>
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
          zh ? '左右键选择时段，回车查看日志' : 'Arrow keys select an interval. Enter opens logs.'
        "
        @focus="move(0)"
        @keydown.left.prevent="move(-1)"
        @keydown.right.prevent="move(1)"
        @keydown.enter="drill(cursor)"
        @blur="chart?.dispatchAction({ type: 'hideTip' })"
      ></div>
      <span
        class="visually-hidden"
        aria-live="polite"
        >{{ data.buckets[cursor] ? details(data.buckets[cursor]) : '' }}</span
      >
    </template>
  </section>
</template>
<style scoped>
.trend {
  min-width: 0;
  background: var(--color-bg-2);
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
header,
.caption {
  display: flex;
  align-items: center;
  gap: 8px 16px;
  flex-wrap: wrap;
}
header {
  justify-content: space-between;
}
h2 {
  font-size: 16px;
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
.caption button {
  background: none;
  border: 0;
  padding: 0;
  color: rgb(var(--primary-6));
  cursor: pointer;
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
  gap: 12px;
  padding-block: 24px;
}
.trend :deep(.arco-radio-group) {
  max-width: 100%;
  flex-wrap: wrap;
}
</style>
