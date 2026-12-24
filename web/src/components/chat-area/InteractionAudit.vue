<template>
  <v-card rounded="lg" elevation="1">
    <v-card-text>
      <v-btn-toggle v-model="view" mandatory density="comfortable" color="primary" class="mb-4" divided>
        <v-btn value="agent">Agent 交互</v-btn>
        <v-btn value="plugin">插件交互</v-btn>
        <v-btn value="archive">历史归档</v-btn>
      </v-btn-toggle>
      <ChatRecordsPage v-if="view === 'archive'" :area-id="areaId" archive />
      <template v-else>
        <v-form @submit.prevent="applyFilters" class="mb-3">
          <v-row dense align="center">
            <v-col cols="12" md="3">
              <v-select v-model="draft.status" :items="statuses" item-title="title" item-value="value" clearable label="执行状态" hide-details density="compact" />
            </v-col>
            <v-col cols="6" md="3"><v-text-field v-model="draft.from" type="date" label="开始日期" hide-details density="compact" /></v-col>
            <v-col cols="6" md="3"><v-text-field v-model="draft.end" type="date" label="结束日期" hide-details density="compact" /></v-col>
            <v-col cols="12" md="3"><v-btn type="submit" variant="tonal" :loading="loading">查询</v-btn></v-col>
          </v-row>
        </v-form>
        <v-alert v-if="listError" type="error" variant="tonal" class="mb-3">{{ listError }}</v-alert>
        <v-data-table :headers="headers" :items="rows" :loading="loading" hide-default-footer :items-per-page="-1" no-data-text="暂无交互">
          <template #item.started_at="{ item }">{{ areaTime(item.started_at) }}</template>
          <template #item.user_id="{ item }">{{ item.user_id || '—' }}</template>
          <template #item.status="{ item }"><v-chip size="small" variant="tonal">{{ statusText(item.status) }}</v-chip></template>
          <template #item.plugin_name="{ item }">{{ item.plugin_name || '—' }} <span class="text-caption">{{ item.plugin_version }}</span></template>
          <template #item.details="{ item }"><v-btn size="small" variant="text" @click="openDetail(item.id)">详情</v-btn></template>
        </v-data-table>
        <v-pagination v-if="total > pageSize" v-model="page" :length="Math.ceil(total / pageSize)" :total-visible="6" class="mt-3" />
      </template>
    </v-card-text>
    <v-dialog v-model="detailOpen" max-width="820">
      <v-card>
        <v-card-title class="d-flex align-center">
          交互详情
          <v-spacer />
          <v-btn variant="text" icon="mdi-close" aria-label="关闭详情" @click="detailOpen = false" />
        </v-card-title>
        <v-card-text>
          <v-progress-linear v-if="detailLoading" indeterminate />
          <v-alert v-else-if="detailError" type="error" variant="tonal">{{ detailError }}</v-alert>
          <template v-else-if="detail">
            <div class="mb-4">
              <strong>{{ detail.plugin_name || 'Agent' }}</strong>
              <span class="ml-2">{{ detail.plugin_version }} · {{ statusText(detail.status) }} · {{ areaTime(detail.started_at) }}</span>
              <div class="text-caption text-medium-emphasis">{{ detail.id }}<template v-if="detail.kind === 'agent'"> · {{ detail.token_count }} Token</template></div>
            </div>
            <div v-if="!detail.events.length" class="text-medium-emphasis">暂无事件</div>
            <v-card v-for="(event, index) in detail.events" :key="index" variant="outlined" class="mb-3">
              <v-card-text>
                <div class="d-flex align-center ga-2 flex-wrap">
                  <strong>{{ eventTitles[event.kind] }}<template v-if="event.name"> · {{ event.name }}</template></strong>
                  <v-chip v-if="event.status" size="x-small">{{ statusText(event.status) }}</v-chip>
                  <v-spacer />
                  <span class="text-caption">{{ areaTime(event.created_at) }}</span>
                </div>
                <div class="text-caption text-medium-emphasis">
                  <template v-if="event.target_id">{{ event.target_type === 'group' ? '目标群' : '目标 QQ' }} {{ event.target_id }} · </template>
                  <template v-if="event.message_id">消息 {{ event.message_id }} · </template>
                  <template v-if="event.call_id">ToolCall {{ event.call_id }}</template>
                  <template v-if="event.execution_id">Execution {{ event.execution_id }}</template>
                  <template v-if="event.parent_execution_id"> · 父执行 {{ event.parent_execution_id }}</template>
                </div>
                <p v-if="event.forgotten" class="text-medium-emphasis mt-2">原文已撤销</p>
                <p v-else-if="event.redacted" class="text-medium-emphasis mt-2">仅保留元数据</p>
                <p v-if="event.content" class="event-text mt-2">{{ event.content }}</p>
                <div v-if="event.arguments" class="mt-2"><div class="text-caption">参数</div><pre class="event-text">{{ event.arguments }}</pre></div>
                <div v-if="event.result" class="mt-2"><div class="text-caption">结果</div><pre class="event-text">{{ event.result }}</pre></div>
                <v-btn v-if="event.record_id && !event.forgotten" variant="text" size="small" color="warning" class="mt-1" @click="forget(event.record_id)">撤销证据</v-btn>
              </v-card-text>
            </v-card>
          </template>
        </v-card-text>
      </v-card>
    </v-dialog>
  </v-card>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { areaTime, chatAreaDetailApi, type Interaction, type InteractionDetail } from '@/api/chat-area'
import { useToastStore } from '@/stores/toast'
import ChatRecordsPage from '@/views/ChatRecordsPage.vue'

const props = defineProps<{ areaId: string }>()
const toast = useToastStore()
const view = ref<'agent' | 'plugin' | 'archive'>('agent')
const rows = ref<Interaction[]>([])
const page = ref(1)
const pageSize = 20
const total = ref(0)
const loading = ref(false)
const listError = ref('')
const detailOpen = ref(false)
const detailLoading = ref(false)
const detailError = ref('')
const detail = ref<InteractionDetail>()
let detailVersion = 0

const statusLabels: Record<string, string> = {
  running: '进行中', completed: '完成', failed: '失败', timeout: '超时', denied: '权限拒绝',
  blocked: '审核拦截', silent: '静默', partial: '部分送达', delivery_failed: '发送失败',
  sent: '已送达', skipped: '跳过', not_executed: '未执行',
}
const eventTitles = { input: '用户输入', tool: '工具调用', delivery: '投递结果', execution: '插件执行' }
const statuses = computed(() => (view.value === 'plugin' ? ['running', 'completed', 'failed'] :
  ['running', 'completed', 'failed', 'timeout', 'denied', 'blocked', 'silent', 'partial', 'delivery_failed'])
  .map(value => ({ value, title: statusText(value) })))
const headers = computed(() => [
  { title: '开始时间', key: 'started_at', sortable: false },
  { title: '触发用户', key: 'user_id', sortable: false },
  ...(view.value === 'plugin' ? [{ title: '插件', key: 'plugin_name', sortable: false }, { title: '入口', key: 'entry', sortable: false }] :
    [{ title: 'Token', key: 'token_count', sortable: false }]),
  { title: '状态', key: 'status', sortable: false },
  { title: '', key: 'details', sortable: false },
])
const emptyFilters = () => ({ status: '', from: '', end: '' })
const draft = ref(emptyFilters())
const filters = ref(emptyFilters())
const refreshKey = ref(0)

function statusText(status: string) {
  return statusLabels[status] || status
}

function applyFilters() {
  if (draft.value.from && draft.value.end && draft.value.from > draft.value.end) {
    toast.error('开始日期须早于或等于结束日期')
    return
  }
  page.value = 1
  filters.value = { ...draft.value }
  refreshKey.value++
}

watch(view, () => {
  page.value = 1
  draft.value = emptyFilters()
  filters.value = emptyFilters()
  detailOpen.value = false
}, { flush: 'sync' })

watch([view, page, refreshKey], async ([kind, currentPage], _, onCleanup) => {
  if (kind === 'archive') return
  let current = true
  onCleanup(() => { current = false })
  loading.value = true
  listError.value = ''
  rows.value = []
  const { status, from, end } = filters.value
  const through = end ? new Date(new Date(`${end}T00:00:00+08:00`).getTime() + 86_400_000).toISOString() : undefined
  try {
    const response = await chatAreaDetailApi.interactions(props.areaId, {
      kind, status: status || undefined, from: from ? `${from}T00:00:00+08:00` : undefined,
      through, limit: pageSize, offset: (currentPage - 1) * pageSize,
    })
    if (!current) return
    rows.value = response.data.data.list
    total.value = response.data.data.total
  } catch {
    if (current) listError.value = '加载交互列表失败'
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })

async function openDetail(id: string) {
  const version = ++detailVersion
  detailOpen.value = true
  detailLoading.value = true
  detailError.value = ''
  detail.value = undefined
  try {
    const response = await chatAreaDetailApi.interaction(props.areaId, id)
    if (version === detailVersion) detail.value = response.data.data
  } catch {
    if (version === detailVersion) detailError.value = '加载交互详情失败'
  } finally {
    if (version === detailVersion) detailLoading.value = false
  }
}

async function forget(recordId: number) {
  const id = detail.value?.id
  if (!id || !window.confirm('撤销这条原文证据，并同步撤销依赖它的派生记忆？')) return
  try {
    await chatAreaDetailApi.forgetEvidence(props.areaId, recordId, '管理面板撤销')
    await openDetail(id)
  } catch {
    toast.error('撤销证据失败')
  }
}
</script>

<style scoped>
.event-text { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
