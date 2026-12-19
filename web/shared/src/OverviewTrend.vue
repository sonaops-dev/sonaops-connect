<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Button, RadioGroup, Radio } from '@arco-design/web-vue'
import { IconCalendarClock, IconEmpty } from '@arco-design/web-vue/es/icon'
import { locale, t } from './locale'
import { colors, rate, type Traffic, type Bucket } from './overview'
import OverviewBreakdown from './OverviewBreakdown.vue'
import type { createChart } from './overviewChart'
const props = defineProps<{ data: Traffic }>()
const mode = ref<'volume' | 'success' | 'http' | 'stream'>('volume')
const chartEl = ref<HTMLDivElement>()
const retry = ref(0),
  failed = ref(false)
const sampleCount = computed(() =>
  mode.value === 'http' || mode.value === 'stream'
    ? props.data[mode.value].count
    : props.data.total,
)
function sampleLabel(count: number) {
  return t('overviewTrend.sampleCount', { count: count.toLocaleString(locale.value) }, count)
}
function samples(b: Bucket) {
  const k = mode.value
  return k === 'http' || k === 'stream' ? b[k].count : b.total
}
function historyAvailable(b: Bucket) {
  return Date.parse(b.to) > Date.parse(props.data.retained_from)
}
const active = computed(() => props.data.buckets.filter((b) => samples(b) > 0))
const timeline = ref(false)
const compact = computed(() => active.value.length <= 2 && !timeline.value)
const percentiles = ['p50_ms', 'p95_ms', 'p99_ms'] as const
const latencyColors = ['#14C9C9', '#165DFF', '#9B62F6']
const latencyMax = computed(() => {
  const k = mode.value
  if (k !== 'http' && k !== 'stream') return 1
  return Math.max(1, ...active.value.map((b) => b[k].p99_ms ?? 0))
})
watch(
  () => props.data.buckets.length,
  () => {
    timeline.value = false
  },
)
const groups = computed(() => ({
  success: t('overviewTrend.success'),
  rejected: t('overviewTrend.rejected'),
  canceled: t('overviewTrend.canceled'),
  errors: t('overviewTrend.systemErrors'),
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
  if (!historyAvailable(b)) return lines.concat(t('overviewTrend.outsideRetention')).join('\n')
  const kind = mode.value
  if (kind === 'volume') {
    lines.push(t('overviewTrend.total', { count: b.total.toLocaleString(locale.value) }))
    for (const k of Object.keys(groups.value) as (keyof typeof colors)[])
      lines.push(
        t('overviewTrend.bucketCategory', {
          label: groups.value[k],
          count: b[k].toLocaleString(locale.value),
        }),
      )
  } else if (kind === 'success')
    lines.push(
      t('overviewTrend.bucketSuccessRate', {
        rate: rate(b.success, b.total),
        success: b.success.toLocaleString(locale.value),
        total: b.total.toLocaleString(locale.value),
      }),
    )
  else {
    lines.push(t('overviewTrend.samples', { count: b[kind].count.toLocaleString(locale.value) }))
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
          barMaxWidth: 32,
          barWidth: '62%',
          color: colors[k],
          data: buckets.map((b) => (historyAvailable(b) ? b[k] : null)),
        }))
      : percent
        ? [
            {
              type: 'line',
              name: t('overviewTrend.successRate'),
              color: colors.success,
              data: buckets.map((b) => (b.total ? (b.success / b.total) * 100 : null)),
            },
          ]
        : percentiles.map((p, i) => ({
            type: 'line',
            name: p.slice(0, 3).toUpperCase(),
            color: latencyColors[i],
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
        splitLine: { lineStyle: { color: border, type: 'dashed' } },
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
        <IconCalendarClock aria-hidden="true" />
        {{
          compact && sampleCount
            ? t('overviewTrend.requestBreakdown')
            : t('overviewTrend.requestTrends')
        }}
      </h2>
      <RadioGroup
        class="dimensions"
        v-if="data.total"
        v-model="mode"
        type="button"
        size="small"
      >
        <Radio value="volume">{{ t('overviewTrend.volume') }}</Radio
        ><Radio value="success">{{ t('overviewTrend.successMode') }}</Radio>
        <Radio value="http">{{ t('overviewTrend.httpLatency') }}</Radio>
        <Radio
          v-if="data.stream_total"
          value="stream"
          >{{ t('overviewTrend.firstEvent') }}</Radio
        >
      </RadioGroup>
    </header>
    <div
      v-if="!data.total"
      class="empty"
    >
      <IconEmpty aria-hidden="true" />
      <slot name="empty">{{ t('overviewTrend.noRequestsTryLongerRange') }}</slot>
    </div>
    <template v-else>
      <div
        v-if="compact && sampleCount"
        class="intervals"
      >
        <div
          v-for="b in active"
          :key="b.from"
          class="bucket"
        >
          <div class="interval">
            {{ label(b.from, true) }} –
            {{ label(b.to, b.from.slice(0, 10) !== b.to.slice(0, 10)) }} UTC
            <span v-if="mode === 'http' || mode === 'stream'">
              {{ sampleLabel(samples(b)) }}
            </span>
          </div>
          <OverviewBreakdown
            v-if="mode === 'volume' || mode === 'success'"
            :bucket="b"
            :groups="groups"
            :percent="mode === 'success'"
          />
          <div
            v-else
            class="percentiles"
          >
            <div
              v-for="(p, i) in percentiles"
              :key="p"
            >
              {{ p.slice(0, 3).toUpperCase() }}
              <i aria-hidden="true">
                <span
                  :style="{
                    background: latencyColors[i],
                    width: (100 * (b[mode][p] ?? 0)) / latencyMax + '%',
                  }"
                />
              </i>
              <span>{{ b[mode][p] === null ? '-' : b[mode][p] + ' ms' }}</span>
            </div>
          </div>
        </div>
      </div>
      <div class="caption">
        <span v-if="compact && sampleCount">{{
          t('overviewTrend.activeIntervals', { active: active.length, total: data.buckets.length })
        }}</span>
        <span v-else>{{ label(data.from, true) }} – {{ label(data.to, true) }} UTC</span>
        <Button
          type="text"
          class="timeline-switch"
          size="small"
          v-if="sampleCount && active.length <= 2"
          @click="timeline = !timeline"
        >
          {{ compact ? t('overviewTrend.fullTimeline') : t('overviewTrend.activeOnly') }}
        </Button>
        <span v-if="!compact && (mode === 'http' || mode === 'stream')">{{
          sampleLabel(sampleCount)
        }}</span>
        <span v-if="data.stream_total">{{
          t('overviewTrend.streams', { count: data.stream_total.toLocaleString(locale) })
        }}</span>
        <span v-if="data.websocket.count">WebSocket {{ data.websocket.count }}</span>
      </div>
      <div
        v-if="!sampleCount"
        class="empty"
      >
        {{ t('overviewTrend.noLatencySamplesForThisPeriod') }}
      </div>
      <template v-else-if="compact">
        <div
          class="timeline"
          aria-hidden="true"
        >
          <i
            v-for="b in data.buckets"
            :key="b.from"
            :class="{ active: samples(b) }"
            :title="details(b)"
          />
        </div>
        <div class="axis">
          <span>{{ label(data.from, true) }}</span>
          <span>{{ label(data.to, true) }}</span>
        </div>
      </template>
      <div
        v-else-if="failed"
        class="empty"
      >
        {{ t('overviewTrend.chartUnavailable')
        }}<Button @click="retryChart">{{ t('pageView.retryPage') }}</Button>
      </div>
      <div
        v-else
        ref="chartEl"
        class="chart"
        :class="{ sparse: active.length <= 2 }"
        tabindex="0"
        role="group"
        :aria-label="t('overviewTrend.useLeftRightArrowKeysBrowse')"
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
  container: trend / inline-size;
  font-variant-numeric: tabular-nums;
  border-radius: var(--overview-radius);
  min-width: 0;
  background: var(--color-bg-2);
  padding: var(--overview-padding);
  display: flex;
  flex-direction: column;
  gap: var(--overview-gap);
}
h2,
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
h2 svg {
  color: rgb(var(--primary-6));
}
.empty svg {
  color: var(--color-text-3);
  font-size: 20px;
}
.intervals {
  display: grid;
  gap: 12px;
  grid-template-columns: minmax(0, 1fr);
}
.timeline-switch {
  margin-left: auto;
  order: 1;
}
.caption,
.empty {
  color: var(--color-text-2);
}
.caption {
  font-size: 12px;
}
.timeline,
.axis,
.interval {
  display: flex;
  gap: 4px;
  justify-content: space-between;
}
.timeline i {
  flex: 1;
  height: 12px;
  border-radius: 3px;
  background: var(--color-fill-3);
}
.timeline .active {
  background: rgb(var(--primary-6));
}
.axis {
  margin-top: -8px;
  color: var(--color-text-2);
  font-size: 12px;
}
.interval {
  justify-content: start;
  align-items: center;
  flex-wrap: wrap;
  line-height: 22px;
  gap: 8px;
}
.interval::before {
  content: '';
  background: rgb(var(--primary-6));
  width: 8px;
  height: 8px;
  border-radius: 2px;
}
.interval span {
  margin-left: auto;
}
.bucket {
  container: bucket / inline-size;
  display: grid;
  gap: 8px;
}
@container trend (min-width: 572px) {
  .intervals:has(.bucket + .bucket) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 24px;
  }
}
@container trend (max-width: 571px) {
  .bucket + .bucket {
    border-top: 1px solid var(--color-border-2);
    padding-top: 12px;
  }
}
.percentiles {
  display: grid;
  grid-template-columns: auto 1fr auto;
  gap: 16px;
  padding-block: 12px;
}
.percentiles div {
  display: grid;
  grid-column: 1/-1;
  grid-template-columns: subgrid;
  align-items: center;
  text-align: right;
}
.percentiles i,
.percentiles i span {
  display: block;
  background: var(--color-fill-2);
  height: 10px;
  border-radius: 4px;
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
