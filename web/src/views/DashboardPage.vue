<template>
  <div>
    <div class="page-header">
      <h1 class="page-title">仪表盘</h1>
      <v-btn prepend-icon="mdi-refresh" variant="tonal" color="primary" :loading="refreshing" @click="refreshDashboard">
        刷新数据
      </v-btn>
    </div>

    <v-alert v-if="overviewError" type="error" variant="tonal" class="mb-4" role="alert">
      {{ overviewError }}
    </v-alert>
    <v-skeleton-loader v-if="refreshing && !overview && !overviewError" type="table-row@5" />

    <template v-if="overview">
      <v-row class="mb-5">
        <v-col cols="12" lg="6" class="d-flex">
          <v-card rounded="lg" elevation="1" color="surface" class="flex-grow-1 d-flex flex-column">
            <v-card-item>
              <template #title>
                <div class="d-flex align-center justify-space-between">
                  <span class="text-h6 font-weight-bold">系统资源</span>
                  <span class="text-caption text-medium-emphasis">{{ overview?.go_version ?? '-' }}</span>
                </div>
              </template>
            </v-card-item>
            <v-card-text class="flex-grow-1 d-flex align-center">
              <div class="resource-grid flex-grow-1">
                <!-- 左：Goroutine 仪表盘 -->
                <div class="goroutine-box">
                  <div ref="goroutineGaugeEl" class="goroutine-gauge-chart" role="img" :aria-label="`Goroutines：${goroutines}`" />
                  <div class="goroutine-label">Goroutines</div>
                </div>

                <!-- 右：进度条 -->
                <div class="flex-grow-1">
                  <div class="progress-item">
                    <div class="progress-head">
                      <span>内存使用</span>
                      <span class="progress-val">{{ heapMB }} MB</span>
                    </div>
                    <v-progress-linear :model-value="heapPct" height="8" rounded color="primary" :bg-color="trackColor" />
                  </div>
                  <div class="progress-item">
                    <div class="progress-head">
                      <span>内存分配</span>
                      <span class="progress-val">{{ allocMB }} MB</span>
                    </div>
                    <v-progress-linear :model-value="allocPct" height="8" rounded color="accent" :bg-color="trackColor" />
                  </div>
                  <div class="progress-item">
                    <div class="progress-head">
                      <span>CPU 核数</span>
                      <span class="progress-val">{{ cpuCount }} 核</span>
                    </div>
                    <v-progress-linear :model-value="cpuPct" height="8" rounded color="info" :bg-color="trackColor" />
                  </div>
                </div>
              </div>
            </v-card-text>
          </v-card>
        </v-col>

        <v-col cols="12" lg="6" class="d-flex">
          <v-card rounded="lg" elevation="1" color="surface" class="flex-grow-1">
            <v-card-item><template #title><span class="text-h6 font-weight-bold">服务状态</span></template></v-card-item>
            <v-card-text class="pa-0">
              <v-table density="compact" hover>
                <thead>
                  <tr>
                    <th class="text-caption font-weight-bold">服务</th>
                    <th class="text-caption font-weight-bold">状态</th>
                    <th class="text-caption font-weight-bold">详情</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td>
                      <span class="status-dot" :class="adapterRunning ? 'active' : 'inactive'" />
                      Adapter
                    </td>
                    <td>
                      <v-chip :color="adapterRunning ? 'success' : adapterStatus ? 'warning' : 'secondary'" size="x-small" variant="tonal">
                        {{ adapterRunning ? '运行中' : adapterStatus ? '已停止' : '状态未知' }}
                      </v-chip>
                    </td>
                    <td class="text-caption text-medium-emphasis">
                      {{ adapterStatus?.running ? adapterStatus.conn_count + ' 个连接' : '—' }}
                    </td>
                  </tr>
                  <tr>
                    <td>
                      <span class="status-dot" :class="overview?.t2i_healthy ? 'active' : 'inactive'" />
                      T2I
                    </td>
                    <td>
                      <v-chip :color="overview?.t2i_active ? 'success' : 'grey'" size="x-small" variant="tonal">
                        {{ overview?.t2i_active ? '已加载' : '未加载' }}
                      </v-chip>
                    </td>
                    <td>
                      <v-chip v-if="overview?.t2i_active" :color="overview?.t2i_healthy ? 'success' : 'error'" size="x-small" variant="tonal">
                        {{ overview?.t2i_healthy ? '正常' : '异常' }}
                      </v-chip>
                    </td>
                  </tr>
                  <tr>
                    <td>
                      <span class="status-dot" :class="overview?.sandbox_healthy ? 'active' : 'inactive'" />
                      Sandbox
                    </td>
                    <td>
                      <v-chip :color="overview?.sandbox_active ? 'success' : 'grey'" size="x-small" variant="tonal">
                        {{ overview?.sandbox_active ? '已加载' : '未加载' }}
                      </v-chip>
                    </td>
                    <td>
                      <v-chip v-if="overview?.sandbox_active" :color="overview?.sandbox_healthy ? 'success' : 'error'" size="x-small" variant="tonal">
                        {{ overview?.sandbox_healthy ? '正常' : '异常' }}
                      </v-chip>
                    </td>
                  </tr>
                  <tr>
                    <td>
                      <span class="status-dot" :class="overview?.rag_healthy ? 'active' : 'inactive'" />
                      RAG-Service
                    </td>
                    <td>
                      <v-chip :color="overview?.rag_active ? 'success' : 'grey'" size="x-small" variant="tonal">
                        {{ overview?.rag_active ? '已加载' : '未加载' }}
                      </v-chip>
                    </td>
                    <td>
                      <v-chip v-if="overview?.rag_active" :color="overview?.rag_healthy ? 'success' : 'error'" size="x-small" variant="tonal">
                        {{ overview?.rag_healthy ? '正常' : '异常' }}
                      </v-chip>
                    </td>
                  </tr>
                  <tr>
                    <td>
                      <span class="status-dot active" />
                      API Server
                    </td>
                    <td>
                      <v-chip color="success" size="x-small" variant="tonal">运行中</v-chip>
                    </td>
                    <td class="text-caption text-medium-emphasis">-</td>
                  </tr>
                </tbody>
              </v-table>
            </v-card-text>
          </v-card>
        </v-col>
      </v-row>
      <h2 class="text-h6 mb-2">关键指标</h2>
      <div class="metrics-grid mb-5">
        <v-card v-for="card in stats" :key="card.label" class="stat-card metric pa-3" color="surface">
          <div>
            <div class="text-caption text-medium-emphasis">{{ card.label }}</div>
            <div class="metric-value">{{ card.value }}</div>
          </div>
          <div class="stat-icon"><v-icon :icon="card.icon" size="20" /></div>
        </v-card>
      </div>
    </template>

    <v-card rounded="lg" elevation="1" color="surface">
      <v-card-text>
        <div class="d-flex align-center justify-space-between flex-wrap ga-3 mb-2">
          <h2 class="text-h6">Token 用量趋势</h2>
          <v-btn-toggle v-model="tokenDays" mandatory density="compact" variant="outlined" color="primary" aria-label="Token 统计范围">
            <v-btn :value="7" size="small">近 7 天</v-btn>
            <v-btn :value="15" size="small">近 15 天</v-btn>
            <v-btn :value="30" size="small">近 30 天</v-btn>
          </v-btn-toggle>
        </div>
        <div class="token-chart-region" :aria-busy="tokenLoading">
          <v-progress-linear v-if="tokenLoading" indeterminate aria-label="加载 Token 用量" />
          <v-alert v-else-if="tokenError" type="error" variant="tonal">{{ tokenError }}</v-alert>
          <div v-else-if="!tokenData.length" class="text-medium-emphasis py-6">暂无 Token 用量</div>
          <div v-if="tokenData.length" ref="chartEl" class="token-chart" role="img" aria-label="Token 用量趋势折线图" />
        </div>
      </v-card-text>
    </v-card>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { init, use, type EChartsType } from 'echarts/core'
import { LineChart, GaugeChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { useTheme } from 'vuetify'
import { overviewApi, adapterApi, type OverviewResp, type AdapterStatus, type DailyTokenUsageResp } from '@/api'

use([LineChart, GaugeChart, GridComponent, TooltipComponent, CanvasRenderer])

const theme = useTheme()
const refreshing = ref(false)
const overviewError = ref('')
const overview = ref<OverviewResp | null>(null)
const adapterStatus = ref<AdapterStatus | null>(null)
const adapterRunning = computed(() => adapterStatus.value?.running === true)
const tokenDays = ref(7)
const tokenLoading = ref(false)
const tokenError = ref('')
const tokenData = ref<DailyTokenUsageResp[]>([])
const chartEl = ref<HTMLDivElement>()
const goroutineGaugeEl = ref<HTMLDivElement>()
let tokenRequest = 0
let chart: EChartsType | undefined
let goroutineGaugeChart: EChartsType | undefined

// ===== 主题感知的图表色 =====
// 从 Vuetify 当前主题的 token 取色，深浅切换时图表随之更新（ECharts 无法直接用 CSS var）
function hexToRgb(hex: string): string {
  const short = hex.replace('#', '')
  const full = short.length === 3 ? short.split('').map(c => c + c).join('') : short
  const n = parseInt(full, 16)
  return `${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}`
}
// surfaceRgb 返回主题 on-surface 色的 RGB 分量；缺失时兜底浅色主题的
// on-surface（#1b2233），避免 undefined 进入 hexToRgb 触发 TypeError。
function surfaceRgb(): string {
  const onSurface = theme.global.current.value.colors['on-surface'] || '#1b2233'
  return hexToRgb(onSurface)
}
function inkColor(alpha: number): string {
  return `rgba(${surfaceRgb()}, ${alpha})`
}
function tokenColor(name: string): string {
  return theme.global.current.value.colors[name] ?? theme.global.current.value.colors.primary
}
// 进度条轨道色：随主题在浅底/深底上都可辨
const trackColor = computed(() => `rgba(${surfaceRgb()}, 0.12)`)

// 系统资源进度条数据（内存使用显示数值，非百分比）
const heapMB = computed(() => Math.round((overview.value?.mem_heap_inuse_bytes ?? 0) / 1048576))
const allocMB = computed(() => Math.round((overview.value?.mem_alloc_bytes ?? 0) / 1048576))
const cpuCount = computed(() => overview.value?.cpu_count ?? 0)
const goroutines = computed(() => overview.value?.goroutine_num ?? 0)

const maxMemMB = computed(() => Math.max(10, Math.ceil(Math.max(heapMB.value, allocMB.value) / 10) * 10))
const maxCpu = computed(() => Math.max(4, Math.ceil(cpuCount.value / 4) * 4))
const maxGoroutines = computed(() => Math.max(10, Math.ceil(goroutines.value / 10) * 10))

const heapPct = computed(() => Math.min(100, Math.round((heapMB.value / maxMemMB.value) * 100)))
const allocPct = computed(() => Math.min(100, Math.round((allocMB.value / maxMemMB.value) * 100)))
const cpuPct = computed(() => Math.min(100, Math.round((cpuCount.value / maxCpu.value) * 100)))

async function fetchTokenUsage() {
  const request = ++tokenRequest
  tokenLoading.value = true
  tokenError.value = ''
  tokenData.value = []
  try {
    const res = await overviewApi.dailyTokenUsage(tokenDays.value)
    if (request === tokenRequest) tokenData.value = res.data.data ?? []
  } catch {
    if (request === tokenRequest) tokenError.value = '加载 Token 用量失败'
  } finally {
    if (request === tokenRequest) tokenLoading.value = false
  }
}

function renderTokenChart() {
  if (!chart) return
  const list = tokenData.value
  const primary = tokenColor('primary')
  chart.setOption({
    grid: { left: 16, right: 16, top: 36, bottom: 8, containLabel: true },
    tooltip: { trigger: 'axis', valueFormatter: (v: unknown) => `${Number(v).toLocaleString()} tokens` },
    xAxis: {
      type: 'category',
      boundaryGap: false,
      data: list.map(i => i.date.slice(5)),
      axisLine: { lineStyle: { color: inkColor(0.25) } },
      axisLabel: { color: inkColor(0.65) },
    },
    yAxis: {
      type: 'value',
      minInterval: 1,
      axisLabel: { color: inkColor(0.65) },
      splitLine: { lineStyle: { color: inkColor(0.1) } },
    },
    series: [{
      name: 'Token',
      type: 'line',
      smooth: true,
      symbolSize: 6,
      data: list.map(i => i.token_count),
      lineStyle: { width: 2, color: primary },
      itemStyle: { color: primary },
      areaStyle: { color: `rgba(${hexToRgb(primary)}, 0.18)` },
    }],
  })
}

const stats = computed(() => [
  { label: '聊天区域', value: overview.value?.chat_area_count ?? 0, icon: 'mdi-forum-outline' },
  { label: '模型服务', value: overview.value?.provider_count ?? 0, icon: 'mdi-brain' },
  { label: '会话', value: overview.value?.session_count ?? 0, icon: 'mdi-chat-outline' },
  { label: '累计 Token', value: formatNumber(overview.value?.total_token_usage ?? 0), icon: 'mdi-chart-line' },
  { label: 'MCP 服务', value: overview.value?.mcp_count ?? 0, icon: 'mdi-server-network' },
  { label: '技能', value: overview.value?.skill_count ?? 0, icon: 'mdi-lightning-bolt-outline' },
  { label: '插件', value: overview.value?.plugin_count ?? 0, icon: 'mdi-puzzle-outline' },
])

async function loadOverview() {
  overviewError.value = ''
  const [summary, adapter] = await Promise.allSettled([overviewApi.get(), adapterApi.getStatus()])
  if (summary.status === 'fulfilled') overview.value = summary.value.data.data
  else overviewError.value = '加载运行概览失败'
  adapterStatus.value = adapter.status === 'fulfilled' ? adapter.value.data.data : null
}

async function refreshDashboard() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    await Promise.all([loadOverview(), fetchTokenUsage()])
  } finally {
    refreshing.value = false
  }
}

// Goroutine 环形仪表盘
function renderGauges() {
  if (!goroutineGaugeChart) return

  const value = goroutines.value
  const max = maxGoroutines.value

  goroutineGaugeChart.setOption({
    series: [{
      type: 'gauge',
      center: ['50%', '50%'],
      radius: '100%',
      startAngle: 210,
      endAngle: -30,
      min: 0,
      max,
      axisLine: { lineStyle: { width: 10, color: [[1, inkColor(0.08)]] } },
      progress: { show: true, width: 10, itemStyle: { color: tokenColor('primary') } },
      pointer: { show: false },
      axisTick: { show: false },
      splitLine: { show: false },
      axisLabel: { show: false },
      detail: {
        valueAnimation: true,
        offsetCenter: [0, '0%'],
        fontSize: 20,
        fontWeight: 700,
        color: tokenColor('on-surface'),
      },
      data: [{ value }],
    }],
  })
}

function formatNumber(value: number) {
  return Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 }).format(value)
}

watch(chartEl, (element, _, onCleanup) => {
  if (!element) return
  const instance = init(element)
  chart = instance
  const observer = new ResizeObserver(() => instance.resize())
  observer.observe(element)
  renderTokenChart()
  onCleanup(() => {
    observer.disconnect()
    instance.dispose()
    chart = undefined
  })
}, { flush: 'post' })

watch(goroutineGaugeEl, (element, _, onCleanup) => {
  if (!element) return
  const instance = init(element)
  goroutineGaugeChart = instance
  const observer = new ResizeObserver(() => instance.resize())
  observer.observe(element)
  renderGauges()
  onCleanup(() => {
    observer.disconnect()
    instance.dispose()
    goroutineGaugeChart = undefined
  })
}, { flush: 'post' })

watch(tokenDays, fetchTokenUsage)
watch([tokenData, theme.global.name], renderTokenChart, { flush: 'post' })
watch([goroutines, theme.global.name], renderGauges, { flush: 'post' })
onMounted(refreshDashboard)
onBeforeUnmount(() => { tokenRequest++ })
</script>

<style scoped>
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(140px, 100%), 1fr));
  gap: 8px;
}

.metric {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
}

.metric-value {
  font-size: clamp(1.2rem, 3vw, 1.75rem);
  font-weight: 700;
}

.metric .stat-icon {
  width: 32px;
  height: 32px;
  border-radius: 8px;
}

.resource-grid {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: center;
  gap: 18px;
}

@media (max-width: 440px) {
  .resource-grid { grid-template-columns: 1fr; }
  .goroutine-box { justify-self: center; }
}

.token-chart-region { min-height: 300px; }
.token-chart {
  width: 100%;
  height: 300px;
}
.goroutine-box {
  width: 150px;
  flex-shrink: 0;
  text-align: center;
}
.goroutine-gauge-chart {
  width: 150px;
  height: 150px;
}
.goroutine-label {
  margin-top: 6px;
  font-size: 12px;
  color: rgba(var(--v-theme-on-surface), 0.55);
}
.progress-item {
  margin-bottom: 22px;
}
.progress-item:last-child {
  margin-bottom: 0;
}
.progress-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
  color: rgba(var(--v-theme-on-surface), 0.7);
  margin-bottom: 8px;
}
.progress-val {
  font-family: 'Space Mono', 'JetBrains Mono', monospace;
  font-weight: 700;
  color: rgb(var(--v-theme-on-surface));
}
</style>
