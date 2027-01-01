<template>
  <div>
    <div class="page-header">
      <div class="d-flex align-center flex-wrap ga-2">
        <h1 class="page-title">Agent 循环</h1>
        <v-chip v-if="loops.length" class="ml-3" color="primary" size="small" label>{{ loops.length }} 个活跃循环</v-chip>
      </div>
      <v-btn variant="text" icon="mdi-refresh" aria-label="刷新 Agent 循环" @click="fetchLoops" :loading="loading" />
    </div>

    <v-card v-if="loops.length">
      <v-data-table
        :headers="headers"
        :items="loops"
        :loading="loading"
        :items-per-page="20"
        items-per-page-text="每页"
        class="elevation-0"
      >
        <template #item.message_type="{ item }">
          <v-chip size="small" :color="item.message_type === 'private' ? 'primary' : 'secondary'" label>
            {{ item.message_type === 'private' ? '私聊' : '群聊' }}
          </v-chip>
        </template>
        <template #item.entry="{ item }"><v-chip size="small" :color="item.entry === 'group_activity' ? 'primary' : 'secondary'" variant="tonal">{{ item.entry === 'group_activity' ? '群聊主动活跃' : '成员消息' }}</v-chip></template>
        <template #item.user_msg="{ item }">
          <span class="text-body-2" style="max-width: 260px; display: inline-block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
            {{ item.user_msg || '-' }}
          </span>
        </template>
        <template #item.current_tool="{ item }">
          <v-chip v-if="item.current_tool" size="small" color="warning" variant="tonal" label>
            <v-icon size="14" class="mr-1">mdi-wrench</v-icon>{{ item.current_tool }}
          </v-chip>
          <span v-else class="text-grey text-caption">思考/生成中…</span>
        </template>
        <template #item.started_at="{ item }">
          {{ formatTime(item.started_at) }}
        </template>
        <template #item.duration="{ item }">
          <span class="text-body-2">{{ formatDuration(item.started_at) }}</span>
        </template>
      </v-data-table>
    </v-card>

    <v-card v-else class="pa-8 d-flex flex-column align-center">
      <v-icon size="48" color="secondary" class="mb-2">mdi-brain</v-icon>
      <div class="text-subtitle-1 text-medium-emphasis">当前没有活跃的 Agent 循环</div>
      <div class="text-caption text-medium-emphasis mt-1">每 3 秒刷新</div>
    </v-card>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { agentLoopApi, type AgentLoopResp } from '@/api'

const loops = ref<AgentLoopResp[]>([])
const loading = ref(false)
let timer: ReturnType<typeof setInterval> | null = null

const headers = [
  { title: '类型', key: 'message_type', width: 80, sortable: false },
  { title: '目标ID', key: 'target_id', width: 110, sortable: false },
  { title: '触发方式', key: 'entry', width: 140, sortable: false },
  { title: '用户QQ', key: 'user_id', width: 110, sortable: false },
  { title: '用户消息', key: 'user_msg', width: 280, sortable: false },
  { title: '当前工具', key: 'current_tool', width: 160, sortable: false },
  { title: '开始时间', key: 'started_at', width: 180 },
  { title: '已运行', key: 'duration', width: 100, sortable: false },
]

async function fetchLoops() {
  loading.value = true
  try {
    const res = await agentLoopApi.list()
    loops.value = (res.data as any)?.data || []
  } catch (e) {
    console.error('Failed to fetch agent loops', e)
  } finally {
    loading.value = false
  }
}

function formatTime(t: string) {
  if (!t) return '-'
  return new Date(t).toLocaleString()
}

function formatDuration(startedAt: string) {
  if (!startedAt) return '-'
  const ms = Date.now() - new Date(startedAt).getTime()
  if (ms < 0) return '0s'
  const s = Math.floor(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${s % 60}s`
  const h = Math.floor(m / 60)
  return `${h}h ${m % 60}m`
}

onMounted(() => {
  fetchLoops()
  timer = setInterval(fetchLoops, 3000)
})
onBeforeUnmount(() => {
  if (timer) clearInterval(timer)
})
</script>
