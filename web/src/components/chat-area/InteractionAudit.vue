<template>
  <section>
    <v-btn-toggle :model-value="view" mandatory density="comfortable" color="primary" class="mb-4 audit-types"
      aria-label="交互类型" @update:model-value="switchView">
      <v-btn value="agent">Agent 交互</v-btn>
      <v-btn value="plugin">插件交互</v-btn>
      <v-btn value="archive">历史归档</v-btn>
    </v-btn-toggle>
    <ChatRecordsPage v-if="view === 'archive'" :area-id="areaId" archive />
    <template v-else>
      <v-form @submit.prevent="applyFilters" class="page-filters">
        <v-select v-model="draft.status" :items="statuses" clearable label="执行状态" variant="outlined" density="compact" hide-details />
        <v-text-field v-model="draft.from" type="date" label="开始日期" variant="outlined" density="compact" hide-details />
        <v-text-field v-model="draft.end" type="date" label="结束日期" variant="outlined" density="compact" hide-details />
        <v-btn type="submit" color="primary" variant="flat" :loading="loading">查询</v-btn>
        <v-btn type="button" variant="text" @click="resetFilters">重置</v-btn>
      </v-form>
      <v-alert v-if="filterError" type="warning" variant="tonal" class="mb-3">{{ filterError }}</v-alert>
      <v-alert v-if="listError" type="error" variant="tonal" class="mb-3">{{ listError }}</v-alert>
      <v-data-table class="scroll-table" :headers="headers" :items="rows" :loading="loading" hide-default-footer :items-per-page="-1" no-data-text="暂无交互">
        <template #item.started_at="{ item }">{{ areaTime(item.started_at) }}</template>
        <template #item.entry="{ item }">{{ item.entry === 'group_activity' ? '群聊主动活跃' : item.entry === 'react' ? '成员消息' : item.entry || '—' }}</template>
        <template #item.user_id="{ item }">{{ item.user_id || '—' }}</template>
        <template #item.status="{ item }"><v-chip size="small" variant="tonal" :color="statusColor(item.status)">{{ statusText(item.status) }}</v-chip></template>
        <template #item.plugin_name="{ item }">{{ item.plugin_name || '—' }} <span class="text-caption">{{ item.plugin_version }}</span></template>
        <template #item.details="{ item }"><v-btn size="small" variant="text" color="primary" @click="showDetail(item.id, $event)">详情</v-btn></template>
      </v-data-table>
      <v-pagination v-if="total > pageSize" :model-value="page" :length="Math.ceil(total / pageSize)" :total-visible="4" class="mt-3" @update:model-value="setPage" />
    </template>

    <v-dialog v-model="detailOpen" max-width="820" :persistent="forgetPending" aria-labelledby="audit-detail-title" @after-leave="detailTrigger?.focus()">
      <v-card>
        <v-card-title class="d-flex align-center">
          <span id="audit-detail-title">交互详情</span>
          <v-spacer />
          <v-btn variant="text" icon="mdi-close" aria-label="关闭详情" data-audit-close @click="detailOpen = false" />
        </v-card-title>
        <v-card-text>
          <v-progress-linear v-if="detailLoading" indeterminate />
          <v-alert v-else-if="detailError" type="error" variant="tonal">{{ detailError }}</v-alert>
          <template v-else-if="detail">
            <div class="mb-4">
              <strong>{{ detail.plugin_name || (detail.entry === 'group_activity' ? 'Agent · 群聊主动活跃' : 'Agent') }}</strong>
              <span class="ml-2">{{ detail.plugin_version }} · {{ statusText(detail.status) }} · {{ areaTime(detail.started_at) }}</span>
              <div class="text-caption text-medium-emphasis">{{ detail.id }}<template v-if="detail.kind === 'agent'"> · {{ detail.token_count }} Token</template></div>
            </div>
            <div v-if="!detail.events.length" class="text-medium-emphasis">暂无事件</div>
            <ol class="audit-events">
              <li v-for="(event, index) in events" :key="index">
                <div class="audit-event">
                  <div class="d-flex align-center ga-2 flex-wrap">
                    <strong>{{ eventTitles[event.kind] }}<template v-if="event.name"> · {{ event.name }}</template></strong>
                    <v-chip v-if="event.status" size="x-small" variant="tonal" :color="statusColor(event.status)">{{ statusText(event.status) }}</v-chip>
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
                  <v-btn v-if="event.record_id && !event.forgotten" variant="text" size="small" color="warning" class="mt-1" @click="confirmForget(event.record_id, $event)">撤销证据</v-btn>
                </div>
              </li>
            </ol>
          </template>
        </v-card-text>
      </v-card>
    </v-dialog>
    <v-dialog v-model="forgetOpen" max-width="480" :persistent="forgetPending" aria-labelledby="audit-forget-title" @after-leave="restoreForgetFocus">
      <v-card>
        <v-card-title id="audit-forget-title">撤销原文证据</v-card-title>
        <v-card-text>
          证据 #{{ forgetID }} 的原文会被清除，仅由这条证据支持的派生记忆也会撤销。
          <v-alert v-if="forgetError" type="error" variant="tonal" class="mt-3">{{ forgetError }}</v-alert>
        </v-card-text>
        <v-card-actions class="justify-end">
          <v-btn variant="text" :disabled="forgetPending" @click="forgetOpen = false">取消</v-btn>
          <v-btn variant="flat" color="error" :loading="forgetPending" @click="forget">确认撤销</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { areaTime, chatAreaDetailApi, type Interaction, type InteractionDetail } from '@/api/chat-area'
import ChatRecordsPage from '@/views/ChatRecordsPage.vue'

const props = defineProps<{ areaId: string }>()
const route = useRoute()
const router = useRouter()
const view = computed(() => route.query.audit === 'plugin' || route.query.audit === 'archive' ? route.query.audit : 'agent')
const rows = ref<Interaction[]>([])
const page = computed(() => {
  const value = Number(route.query.auditPage)
  return Number.isSafeInteger(value) && value > 1 && value <= 1000000 ? value : 1
})
const pageSize = 20
const total = ref(0)
const loading = ref(false)
const listError = ref('')
const detailOpen = ref(false)
const detailLoading = ref(false)
const detailError = ref('')
const detail = ref<InteractionDetail>()
let detailVersion = 0
let detailTrigger: HTMLElement | undefined
let forgetTrigger: HTMLElement | undefined
const forgetID = ref<number>()
const forgetOpen = ref(false)
const forgetPending = ref(false)
const forgetError = ref('')
const events = computed(() => [...(detail.value?.events ?? [])].sort((left, right) =>
  Date.parse(left.created_at) - Date.parse(right.created_at)))
onBeforeUnmount(() => { detailVersion++ })

const statusLabels: Record<string, string> = {
  running: '进行中', completed: '完成', failed: '失败', timeout: '超时', denied: '权限拒绝',
  canceled: '已取消', unknown: '投递未知', started: '已开始', blocked: '审核拦截', silent: '静默', partial: '部分送达', delivery_failed: '发送失败',
  sent: '已送达', skipped: '跳过', not_executed: '未执行',
}
const eventTitles = { input: '用户输入', tool: '工具调用', delivery: '投递结果', execution: '插件执行', trigger: '系统触发' }
const statuses = computed(() => (view.value === 'plugin' ? ['running', 'completed', 'failed'] :
  ['running', 'completed', 'failed', 'timeout', 'denied', 'blocked', 'silent', 'partial', 'delivery_failed', 'canceled', 'unknown'])
  .map(value => ({ value, title: statusText(value) })))
const headers = computed(() => [
  { title: '开始时间', key: 'started_at', sortable: false },
  { title: '触发用户', key: 'user_id', sortable: false },
  ...(view.value === 'plugin' ? [{ title: '插件', key: 'plugin_name', sortable: false }, { title: '入口', key: 'entry', sortable: false }] :
    [{ title: '入口', key: 'entry', sortable: false }, { title: 'Token', key: 'token_count', sortable: false }]),
  { title: '状态', key: 'status', sortable: false },
  { title: '', key: 'details', sortable: false },
])
const emptyFilters = () => ({ status: '', from: '', end: '' })
const draft = ref(emptyFilters())
const daysPattern = /^\d{4}-\d{2}-\d{2}$/
function readDate(value: unknown) {
  return typeof value === 'string' && daysPattern.test(value) && Number.isFinite(Date.parse(value)) ? value : ''
}
const from = computed(() => readDate(route.query.from))
const end = computed(() => readDate(route.query.end))
const status = computed(() => statuses.value.find(item => item.value === route.query.status)?.value ?? '')
const filterError = ref('')
const refreshKey = ref(0)

function statusText(status: string) {
  return statusLabels[status] || status
}

function statusColor(status: string) {
  if (['completed', 'sent'].includes(status)) return 'success'
  if (['failed', 'delivery_failed'].includes(status)) return 'error'
  if (['timeout', 'denied', 'blocked', 'partial', 'unknown'].includes(status)) return 'warning'
  return status === 'running' ? 'primary' : 'secondary'
}

function applyFilters() {
  filterError.value = ''
  if (draft.value.from && draft.value.end && draft.value.from > draft.value.end) {
    filterError.value = '开始日期须早于或等于结束日期'
    return
  }
  const query = {
    ...route.query, from: draft.value.from || undefined, end: draft.value.end || undefined,
    status: draft.value.status || undefined, auditPage: undefined,
  }
  if (router.resolve({ query }).fullPath === route.fullPath) refreshKey.value++
  else void router.push({ query })
}

function resetFilters() {
  draft.value = emptyFilters()
  applyFilters()
}

function switchView(value: unknown) {
  if ((value !== 'agent' && value !== 'plugin' && value !== 'archive') || value === view.value) return
  void router.push({ query: {
    ...route.query, audit: value === 'agent' ? undefined : value,
    status: undefined, from: undefined, end: undefined, auditPage: undefined,
    archiveRole: undefined, archivePage: undefined, archiveLimit: undefined,
  } })
}

function setPage(value: number) {
  void router.push({ query: { ...route.query, auditPage: value > 1 ? String(value) : undefined } })
}

watch([view, status, from, end], ([, selectedStatus, start, finish]) => {
  draft.value = { status: selectedStatus, from: start, end: finish }
  filterError.value = ''
}, { immediate: true })

watch(view, () => {
  forgetOpen.value = false
  detailOpen.value = false
  total.value = 0
})
watch(detailOpen, (open) => { if (!open) detailVersion++ })

watch([view, page, status, from, end, refreshKey], async ([kind, currentPage, selectedStatus, start, finish], _, onCleanup) => {
  if (kind === 'archive') return
  let current = true
  onCleanup(() => { current = false })
  loading.value = true
  listError.value = ''
  rows.value = []
  const through = finish ? new Date(new Date(`${finish}T00:00:00+08:00`).getTime() + 86_400_000).toISOString() : undefined
  try {
    const response = await chatAreaDetailApi.interactions(props.areaId, {
      kind, status: selectedStatus || undefined, from: start ? `${start}T00:00:00+08:00` : undefined,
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

function showDetail(id: string, event: MouseEvent) {
  detailTrigger = event.currentTarget as HTMLElement
  detailOpen.value = true
  void loadDetail(id)
}

async function loadDetail(id: string) {
  const version = ++detailVersion
  detailLoading.value = true
  detailError.value = ''
  if (detail.value?.id !== id) detail.value = undefined
  try {
    const response = await chatAreaDetailApi.interaction(props.areaId, id)
    if (version === detailVersion) detail.value = response.data.data
  } catch {
    if (version === detailVersion) detailError.value = '加载交互详情失败'
  } finally {
    if (version === detailVersion) detailLoading.value = false
  }
}

function confirmForget(recordId: number, event: MouseEvent) {
  forgetTrigger = event.currentTarget as HTMLElement
  forgetID.value = recordId
  forgetError.value = ''
  forgetOpen.value = true
}

function restoreForgetFocus() {
  if (!detailOpen.value) return
  if (forgetTrigger?.isConnected) forgetTrigger.focus()
  else document.querySelector<HTMLElement>('[data-audit-close]')?.focus()
}

async function forget() {
  const id = detail.value?.id
  const recordId = forgetID.value
  const version = detailVersion
  if (!id || !recordId || forgetPending.value) return
  forgetPending.value = true
  forgetError.value = ''
  try {
    await chatAreaDetailApi.forgetEvidence(props.areaId, recordId, '管理面板撤销')
    if (version === detailVersion) {
      // Hide the revoked evidence while requesting its updated projection.
      detail.value = undefined
      forgetOpen.value = false
      await loadDetail(id)
    }
  } catch {
    if (version === detailVersion) forgetError.value = '撤销证据失败，可重试'
  } finally {
    forgetPending.value = false
  }
}
</script>

<style scoped>
.audit-types { max-width: 100%; }
.audit-events { padding-inline-start: 18px; list-style: none; }
.audit-events li { border-inline-start: 1px solid rgba(var(--v-theme-primary), 0.25); }
.audit-event { padding: 0 0 18px 16px; position: relative; overflow-wrap: anywhere; }
.audit-event::before {
  content: '';
  position: absolute;
  inset-inline-start: -4px;
  inset-block-start: 8px;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: rgb(var(--v-theme-primary));
}
.event-text { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
