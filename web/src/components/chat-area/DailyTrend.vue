<template>
  <v-card rounded="lg" elevation="1">
    <v-card-title>{{ title }}</v-card-title>
    <v-card-text>
      <div ref="canvas" class="trend-chart" role="img" :aria-label="title" />
    </v-card-text>
  </v-card>
</template>

<script setup lang="ts">
import { ref, watch, onBeforeUnmount, onMounted } from 'vue'
import { useTheme } from 'vuetify'
import { init, use } from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import type { DailyActivity } from '@/api/chat-area'

use([LineChart, GridComponent, TooltipComponent, CanvasRenderer])

const props = defineProps<{ title: string; days: DailyActivity[]; metric: 'tokens' | 'messages' }>()
const canvas = ref<HTMLDivElement>()
const theme = useTheme()
let chart: ReturnType<typeof init> | undefined
let observer: ResizeObserver | undefined

function draw() {
  if (!chart) return
  const colors = theme.current.value.colors
  const color = props.metric === 'tokens' ? colors.primary : colors.accent
  chart.setOption({
    color: [color],
    textStyle: { color: colors['on-surface'] },
    grid: { top: 20, bottom: 28, left: 42, right: 20, containLabel: true },
    tooltip: { trigger: 'axis', valueFormatter: (value: unknown) => value == null ? '未采集' : String(value) },
    xAxis: {
      type: 'category', boundaryGap: true, data: props.days.map(day => day.date),
      axisLabel: { color: colors['on-surface'], formatter: (value: string) => value.slice(5) },
    },
    yAxis: { type: 'value', min: 0, minInterval: 1, axisLabel: { color: colors['on-surface'] } },
    series: [{
      name: props.title, type: 'line', showSymbol: true, symbolSize: 5,
      data: props.days.map(day => day[props.metric]), connectNulls: false,
    }],
  })
}

onMounted(() => {
  if (!canvas.value) return
  chart = init(canvas.value)
  observer = new ResizeObserver(() => chart?.resize())
  observer.observe(canvas.value)
  draw()
})
watch([() => props.days, () => theme.current.value], draw)
onBeforeUnmount(() => {
  observer?.disconnect()
  chart?.dispose()
})
</script>

<style scoped>
.trend-chart { height: 255px; width: 100%; }
</style>
