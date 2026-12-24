<template>
  <div>
    <div v-if="!areaId" class="page-header"><h1 class="page-title">Chat Records</h1></div>

    <!-- Filters -->
    <v-card rounded="lg" elevation="1" class="mb-4 pa-4">
      <v-form class="page-filters mb-0" @submit.prevent="applyQuery">
        <v-select v-if="!areaId" v-model="chatAreaId" :items="chatAreaItems" label="聊天区域"
          density="compact" variant="outlined" hide-details clearable />
        <v-select :model-value="role" :items="roles" label="角色" density="compact" variant="outlined" hide-details @update:model-value="setRole" />
        <v-text-field v-model.number="limitDraft" label="每页数量" type="number" min="1" max="100"
          density="compact" variant="outlined" hide-details />
        <v-btn type="submit" color="primary" variant="tonal" :loading="loading">查询</v-btn>
      </v-form>
    </v-card>

    <v-data-table class="scroll-table" v-if="chatAreaId" :headers="headers" :items="records" :loading="loading" :items-per-page="-1" hide-default-footer no-data-text="暂无聊天记录" hover>
      <template #item.role="{ item }">
        <v-chip size="small" variant="tonal" :color="roleColor(item.role)">{{ item.role }}</v-chip>
      </template>
      <template #item.content="{ item }">
        <div style="max-width:400px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" class="text-caption">{{ item.content }}</div>
      </template>
      <template #item.tool_calls="{ item }">{{ item.tool_calls ? '有' : '—' }}</template>
      <template #item.actions="{ item }">
        <v-btn size="small" variant="text" color="primary" @click="openDetail(item, $event)">详情</v-btn>
      </template>
    </v-data-table>

    <div v-else class="empty-state"><v-icon class="empty-icon" color="secondary">mdi-message-text</v-icon><div class="empty-text">请选择聊天区域</div></div>

    <!-- Pagination -->
    <div v-if="total > perPage" class="d-flex align-center justify-center mt-4">
      <v-pagination :model-value="page" :length="pageCount" :total-visible="4" @update:model-value="setPage" />
    </div>

    <!-- 消息详情弹窗 -->
    <v-dialog v-model="detailDialog" max-width="900" aria-label="消息详情" @after-leave="detailTrigger?.focus()">
      <v-card rounded="lg">
        <v-card-title class="d-flex align-center justify-space-between pa-4">
          <div class="d-flex align-center" style="gap:12px">
            <v-chip size="small" variant="tonal" :color="roleColor(detail.role)">{{ detail.role }}</v-chip>
            <span class="text-body-1">消息详情</span>
          </div>
          <v-btn icon="mdi-close" size="small" variant="text" aria-label="关闭消息详情" @click="detailDialog = false" />
        </v-card-title>
        <v-divider />
        <v-card-text class="pa-0">
          <v-row no-gutters>
            <!-- 左：元信息 (1 份) -->
            <v-col cols="12" sm="4" class="detail-left pa-4">
              <div class="detail-label">ID</div>
              <div class="detail-value mb-4">{{ detail.id }}</div>
              <div class="detail-label">Chat Area</div>
              <div class="detail-value mb-4">{{ detail.chat_area_id }}</div>
              <div class="detail-label">用户 QQ</div>
              <div class="detail-value mb-4">{{ detail.user_id }}</div>
              <div class="detail-label">Token 数</div>
              <div class="detail-value mb-4">{{ detail.token_count }}</div>
              <div class="detail-label">时间</div>
              <div class="detail-value">{{ formatTime(detail.created_at) }}</div>
            </v-col>

            <!-- 右：内容 + Tool Calls (2 份) -->
            <v-col cols="12" sm="8" class="detail-right pa-4">
              <div class="text-caption text-medium-emphasis mb-2">内容</div>
              <div class="content-box">{{ detail.forgotten_at ? '原文已撤销' : detail.content }}</div>

              <div v-if="hasToolCalls" class="mt-4">
                <div class="text-caption text-medium-emphasis mb-2">Tool Calls (JSON)</div>
                <pre class="code-block">{{ toolCallsJson }}</pre>
              </div>
            </v-col>
          </v-row>
        </v-card-text>
        <v-divider />
        <v-card-actions class="pa-4">
          <v-spacer />
          <v-btn variant="text" @click="detailDialog = false">关闭</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatRecordApi, chatAreaApi, type ChatRecordResp, type ChatAreaResp } from '@/api'
import { chatAreaDetailApi } from '@/api/chat-area'
import { useToastStore } from '@/stores/toast'

const props = defineProps<{ areaId?: string; archive?: boolean }>()
const toastStore = useToastStore()
const route = useRoute()
const router = useRouter()
const loading = ref(false)
const chatAreaId = ref(props.areaId || '')
const localRole = ref('')
const localLimit = ref(20)
const localPage = ref(1)
const limitDraft = ref(20)
const records = ref<ChatRecordResp[]>([])
const total = ref(0)
const chatAreaItems = ref<{ label: string; value: string }[]>([])
const detailDialog = ref(false)
const detail = ref<ChatRecordResp>(emptyDetail())
let detailTrigger: HTMLElement | undefined
let request = 0

const roles = [
  { title: '全部', value: '' }, { title: '用户', value: 'user' },
  { title: '助手', value: 'assistant' }, { title: '工具', value: 'tool' },
]

function positiveInteger(value: unknown, fallback: number, max: number) {
  const number = Number(value)
  return Number.isSafeInteger(number) && number > 0 ? Math.min(number, max) : fallback
}

const role = computed(() => props.archive ? roles.find(item => item.value === route.query.archiveRole)?.value ?? '' : localRole.value)
const perPage = computed(() => props.archive ? positiveInteger(route.query.archiveLimit, 20, 100) : localLimit.value)
const page = computed(() => props.archive ? positiveInteger(route.query.archivePage, 1, 1000000) : localPage.value)
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / perPage.value)))

watch(perPage, (value) => { limitDraft.value = value }, { immediate: true })
onBeforeUnmount(() => { request++ })

const headers = [
  { title: 'ID', key: 'id' }, { title: '用户 QQ', key: 'user_id' }, { title: 'Role', key: 'role' },
  { title: '内容', key: 'content' }, { title: 'Token', key: 'token_count' }, { title: 'Tool Calls', key: 'tool_calls' },
  { title: '时间', key: 'created_at' }, { title: '操作', key: 'actions', sortable: false },
]

async function fetchChatAreas() {
  try {
    const list = (await chatAreaApi.list()).data.data || []
    chatAreaItems.value = list.map((area: ChatAreaResp) => ({
      label: `${area.area_type === 'private' ? '私聊' : '群聊'} ${area.target_id} (${area.id.slice(0, 8)})`,
      value: area.id,
    }))
  } catch {
    toastStore.error('获取聊天区域列表失败')
  }
}

async function fetchRecords() {
  const version = ++request
  if (!chatAreaId.value) {
    loading.value = false
    records.value = []
    total.value = 0
    return
  }
  loading.value = true
  try {
    const params = { limit: perPage.value, offset: (page.value - 1) * perPage.value, role: role.value || undefined }
    const response = props.archive
      ? await chatAreaDetailApi.archive(chatAreaId.value, params)
      : await chatRecordApi.list(chatAreaId.value, params)
    if (version !== request) return
    records.value = response.data.data.list ?? []
    total.value = response.data.data.total
    if (page.value > pageCount.value) setPage(pageCount.value, true)
  } catch {
    if (version === request) toastStore.error('查询聊天记录失败')
  } finally {
    if (version === request) loading.value = false
  }
}

function setRole(value: string) {
  if (props.archive) {
    void router.push({ query: { ...route.query, archiveRole: value || undefined, archivePage: undefined } })
  } else {
    localPage.value = 1
    localRole.value = value
  }
}

function setPage(value: number, replace = false) {
  if (props.archive) {
    const target = { query: { ...route.query, archivePage: value > 1 ? String(value) : undefined } }
    if (replace) void router.replace(target)
    else void router.push(target)
  } else {
    localPage.value = value
  }
}

function applyQuery() {
  const limit = positiveInteger(limitDraft.value, 20, 100)
  limitDraft.value = limit
  if (props.archive) {
    const target = { query: { ...route.query, archivePage: undefined, archiveLimit: limit === 20 ? undefined : String(limit) } }
    if (router.resolve(target).fullPath === route.fullPath) void fetchRecords()
    else void router.push(target)
  } else if (localPage.value !== 1 || localLimit.value !== limit) {
    localPage.value = 1
    localLimit.value = limit
  } else {
    void fetchRecords()
  }
}

watch(chatAreaId, () => {
  localPage.value = 1
  records.value = []
  total.value = 0
}, { flush: 'sync' })
watch([chatAreaId, role, page, perPage], fetchRecords, { immediate: true })

function emptyDetail(): ChatRecordResp {
  return { id: 0, chat_area_id: '', user_id: 0, role: '', content: '', token_count: 0, tool_calls: null, source: '', created_at: '' }
}

const roleColor = (r: string): string => (r === 'user' ? 'primary' : r === 'assistant' ? 'success' : 'warning')

const hasToolCalls = computed(() => !!detail.value.tool_calls)

const toolCallsJson = computed(() => {
  if (!detail.value.tool_calls) return '// 无 Tool Calls'
  try { return JSON.stringify(detail.value.tool_calls, null, 2) } catch { return '// 序列化失败' }
})

function formatTime(t: string): string {
  try { return new Date(t).toLocaleString('zh-CN', { hour12: false }) } catch { return t }
}

function openDetail(item: ChatRecordResp, event: MouseEvent) {
  detailTrigger = event.currentTarget as HTMLElement
  detail.value = { ...item }
  detailDialog.value = true
}

onMounted(() => { if (!props.areaId) void fetchChatAreas() })
</script>

<style scoped>
.detail-left {
  background: rgba(var(--v-theme-surface-variant), 0.05);
  border-right: 1px solid rgba(var(--v-theme-on-surface), 0.08);
}
.detail-right {
  display: flex;
  flex-direction: column;
}
.detail-label {
  font-size: 12px;
  color: rgba(var(--v-theme-on-surface), 0.5);
  margin-bottom: 4px;
}
.detail-value {
  font-size: 13px;
  color: rgb(var(--v-theme-on-surface));
  word-break: break-all;
}
.content-box {
  font-size: 13px;
  line-height: 1.7;
  white-space: pre-wrap;
  word-break: break-word;
  max-height: 320px;
  overflow-y: auto;
  padding: 12px;
  background: rgba(var(--v-theme-on-surface), 0.04);
  border-radius: 8px;
  border: 1px solid rgba(var(--v-theme-on-surface), 0.08);
}
:deep(.v-data-table__tr:hover) {
  background: rgba(var(--v-theme-primary), 0.04) !important;
}
</style>
