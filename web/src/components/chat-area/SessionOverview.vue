<template>
  <div>
    <div v-if="snapshot" class="session-summary mb-4">
      <span>累计 Token <strong>{{ snapshot.token_usage.toLocaleString() }}</strong></span>
      <span class="text-medium-emphasis">快照更新 {{ areaTime(snapshot.refreshed_at) }}</span>
    </div>
    <v-progress-linear v-if="sessionLoading" indeterminate class="mb-3" aria-label="加载会话快照" />
    <v-alert v-else-if="sessionError" type="error" variant="tonal" class="mb-4">
      {{ sessionError }}
      <template #append><v-btn variant="text" @click="emit('retry')">重试</v-btn></template>
    </v-alert>

    <v-alert v-if="snapshot?.refresh_failed" variant="tonal" type="warning" density="compact" class="mb-3">
      {{ areaTime(snapshot.refresh_attempt_at) }} 刷新失败。{{ snapshot.refreshed_at ? '正在显示上次成功快照。' : '暂无成功快照。' }}
    </v-alert>

    <div class="d-flex align-center flex-wrap ga-2 mb-3">
      <h2 class="text-h6">每日趋势</h2>
      <v-spacer />
      <v-select v-model="days" variant="outlined" :items="areaRanges" label="统计范围" hide-details density="compact" class="range" />
    </div>
    <v-progress-linear v-if="loading" indeterminate class="mb-3" />
    <v-alert v-if="errorMessage" type="error" variant="tonal" class="mb-3">
      {{ errorMessage }}
      <template #append><v-btn variant="text" @click="statsRetry++">重试</v-btn></template>
    </v-alert>
    <template v-if="stats">
      <div class="text-caption text-medium-emphasis mb-3">
        北京时间 · 采集始于 {{ areaTime(stats.started_at) }} · 空白日期未采集
      </div>
      <v-row>
        <v-col cols="12" md="6"><DailyTrend title="每日 Token" :days="stats.days" metric="tokens" /></v-col>
        <v-col cols="12" md="6"><DailyTrend title="每日发言数" :days="stats.days" metric="messages" /></v-col>
      </v-row>
      <v-card v-if="snapshot?.area_type === 'group' || stats.top_members.length > 0" rounded="lg" elevation="1" class="mt-4">
        <v-card-title>发言最多的 10 位群成员</v-card-title>
        <v-table density="compact">
          <thead><tr><th>排名</th><th>群名片 / 昵称</th><th>QQ</th><th>发言数</th></tr></thead>
          <tbody>
            <tr v-for="(member, index) in stats.top_members" :key="member.user_id">
              <td>{{ index + 1 }}</td><td>{{ member.name || '—' }}</td><td>{{ member.user_id }}</td><td>{{ member.messages }}</td>
            </tr>
            <tr v-if="stats.top_members.length === 0"><td colspan="4" class="text-medium-emphasis">该时间范围内暂无发言</td></tr>
          </tbody>
        </v-table>
      </v-card>
    </template>

    <v-expansion-panels v-if="snapshot" variant="accordion" class="mt-4">
      <v-expansion-panel title="会话元数据">
        <v-expansion-panel-text>
          <v-btn prepend-icon="mdi-refresh" variant="tonal" :loading="refreshing" class="mb-3" @click="refresh">
            刷新快照
          </v-btn>
          <Codemirror :model-value="metadataJson" :extensions="extensions" :disabled="true" />
        </v-expansion-panel-text>
      </v-expansion-panel>
    </v-expansion-panels>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { basicSetup } from 'codemirror'
import { json } from '@codemirror/lang-json'
import { Codemirror } from 'vue-codemirror'
import { cmCodeMirrorTheme } from '@/theme/codemirrorTheme'
import { areaRanges, areaTime, chatAreaDetailApi, type AreaStatistics, type SessionSnapshot } from '@/api/chat-area'
import { useToastStore } from '@/stores/toast'
import DailyTrend from './DailyTrend.vue'

const props = defineProps<{ areaId: string; snapshot?: SessionSnapshot; sessionLoading: boolean; sessionError: string }>()
const emit = defineEmits<{ refresh: [snapshot: SessionSnapshot]; retry: [] }>()
const toast = useToastStore()
const metadataJson = computed(() => JSON.stringify(props.snapshot?.metadata ?? {}, null, 2))
const extensions = [basicSetup, json(), ...cmCodeMirrorTheme()]
const days = ref(30)
const statsRetry = ref(0)
let mounted = true
onBeforeUnmount(() => { mounted = false })
const loading = ref(false)
const refreshing = ref(false)
const errorMessage = ref('')
const stats = ref<AreaStatistics>()

watch([days, statsRetry], async ([range], _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  loading.value = true
  stats.value = undefined
  errorMessage.value = ''
  try {
    const response = await chatAreaDetailApi.statistics(props.areaId, range)
    if (current) stats.value = response.data.data
  } catch {
    if (current) errorMessage.value = '加载会话统计失败'
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })

async function refresh() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    const response = await chatAreaDetailApi.refresh(props.areaId)
    if (mounted) emit('refresh', response.data.data)
  } catch {
    if (mounted) toast.error('刷新元数据失败')
  } finally {
    refreshing.value = false
  }
}
</script>

<style scoped>
.range { max-width: 160px; }
.session-summary {
  display: flex;
  gap: 8px 24px;
  flex-wrap: wrap;
  font-size: 0.875rem;
}
.session-summary strong { margin-inline-start: 4px; }
</style>
