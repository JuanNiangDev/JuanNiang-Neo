<template>
  <div>
    <v-card rounded="lg" elevation="1" class="mb-4">
      <v-card-title class="d-flex align-center ga-2 flex-wrap">
        Session 元数据
        <v-spacer />
        <v-btn prepend-icon="mdi-refresh" variant="tonal" :loading="refreshing" @click="refresh">刷新</v-btn>
      </v-card-title>
      <v-card-text>
        <div class="d-flex flex-wrap ga-5 mb-4">
          <div><div class="text-caption text-medium-emphasis">累计 Token</div><strong>{{ snapshot.token_usage.toLocaleString() }}</strong></div>
          <div><div class="text-caption text-medium-emphasis">快照更新时间</div>{{ areaTime(snapshot.refreshed_at) }}</div>
        </div>
        <v-alert v-if="snapshot.refresh_failed" variant="tonal" type="warning" density="compact" class="mb-3">
          {{ areaTime(snapshot.refresh_attempt_at) }} 刷新失败。{{ snapshot.refreshed_at ? '正在显示上次成功快照。' : '暂无成功快照。' }}
        </v-alert>
        <Codemirror :model-value="metadataJson" :extensions="extensions" :disabled="true" />
      </v-card-text>
    </v-card>

    <div class="d-flex align-center flex-wrap ga-2 mb-3">
      <h2 class="text-h6">每日趋势</h2>
      <v-spacer />
      <v-select v-model="days" :items="areaRanges" label="统计范围" hide-details density="compact" class="range" />
    </div>
    <v-progress-linear v-if="loading" indeterminate class="mb-3" />
    <v-alert v-if="errorMessage" type="error" variant="tonal" class="mb-3">{{ errorMessage }}</v-alert>
    <template v-if="stats">
      <div class="text-caption text-medium-emphasis mb-3">
        统计按北京时间汇总，采集始于 {{ areaTime(stats.started_at) }}。折线空白表示该日期未采集。
      </div>
      <v-row>
        <v-col cols="12" md="6"><DailyTrend title="每日 Token" :days="stats.days" metric="tokens" /></v-col>
        <v-col cols="12" md="6"><DailyTrend title="每日发言数" :days="stats.days" metric="messages" /></v-col>
      </v-row>
      <v-card v-if="snapshot.area_type === 'group'" rounded="lg" elevation="1" class="mt-4">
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
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { basicSetup } from 'codemirror'
import { json } from '@codemirror/lang-json'
import { Codemirror } from 'vue-codemirror'
import { cmCodeMirrorTheme } from '@/theme/codemirrorTheme'
import { areaRanges, areaTime, chatAreaDetailApi, type AreaStatistics, type SessionSnapshot } from '@/api/chat-area'
import { useToastStore } from '@/stores/toast'
import DailyTrend from './DailyTrend.vue'

const props = defineProps<{ snapshot: SessionSnapshot }>()
const emit = defineEmits<{ refresh: [snapshot: SessionSnapshot] }>()
const toast = useToastStore()
const metadataJson = computed(() => JSON.stringify(props.snapshot.metadata, null, 2))
const extensions = [basicSetup, json(), ...cmCodeMirrorTheme()]
const days = ref(30)
const loading = ref(false)
const refreshing = ref(false)
const errorMessage = ref('')
const stats = ref<AreaStatistics>()

watch(days, async (range, _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  loading.value = true
  stats.value = undefined
  errorMessage.value = ''
  try {
    const response = await chatAreaDetailApi.statistics(props.snapshot.chat_area_id, range)
    if (current) stats.value = response.data.data
  } catch {
    if (current) errorMessage.value = '加载会话统计失败'
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })

async function refresh() {
  refreshing.value = true
  try {
    const response = await chatAreaDetailApi.refresh(props.snapshot.chat_area_id)
    emit('refresh', response.data.data)
  } catch {
    toast.error('刷新元数据失败')
  } finally {
    refreshing.value = false
  }
}
</script>

<style scoped>
.range { max-width: 160px; }
</style>
