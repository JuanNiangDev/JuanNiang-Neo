<template>
  <div>
    <div v-if="!areaId" class="page-header">
      <h1 class="page-title">Agent 记忆</h1>
    </div>

    <v-tabs v-if="!areaId" :model-value="section" @update:model-value="switchSection" class="settings-tabs memory-primary mb-3" aria-label="记忆管理">
      <v-tab v-for="item in sections" :key="item.value" :value="item.value" :prepend-icon="item.icon">{{ item.title }}</v-tab>
    </v-tabs>

    <div class="memory-toolbar">
      <v-tabs :model-value="panel" @update:model-value="switchPanel" class="memory-subtabs" density="compact"
        aria-label="记忆管理子项">
        <v-tab v-for="item in panels" :key="item.value" :value="item.value">{{ item.title }}</v-tab>
      </v-tabs>
      <v-autocomplete v-if="!areaId && requiresArea" :model-value="chatAreaId || null"
        :items="areas" :loading="areasLoading" density="compact" hide-details label="聊天区域"
        class="settings-area-select" @update:model-value="switchArea" />
    </div>

    <v-alert v-if="requiresArea && !areaId && areasError" type="error" variant="tonal" density="compact" class="mb-4">
      {{ areasError }}
      <template #append><v-btn variant="text" @click="loadAreas">重试</v-btn></template>
    </v-alert>
    <v-card v-if="requiresArea && !chatAreaId" variant="outlined" class="settings-card pa-6 text-medium-emphasis">
      {{ areasLoading ? '正在加载聊天区域' : areas.length ? '请选择聊天区域' : '暂无聊天区域' }}
    </v-card>

    <v-card v-else-if="panel === 'items'" variant="outlined" class="settings-card">
      <div class="settings-card-heading">
        <h2 ref="itemHeading" tabindex="-1">记忆条目</h2>
        <div class="d-flex align-center flex-wrap ga-2">
          <span class="text-caption text-medium-emphasis" v-if="!panelLoading && !panelError">共 {{ totalItems }} 条</span>
          <v-btn color="primary" variant="flat" size="small" prepend-icon="mdi-plus" @click="newMemoryOpen = true">新增记忆</v-btn>
        </div>
      </div>
      <v-card-text>
        <v-form class="page-filters memory-filters mb-2" @submit.prevent="applyFilters">
          <v-select v-model="filters.kind" clearable label="类型" :items="kindOptions" density="compact" hide-details />
          <v-select v-model="filters.status" clearable label="状态" :items="statusOptions" density="compact" hide-details />
          <v-btn type="button" variant="text" :aria-expanded="advancedFilters" @click="advancedFilters = !advancedFilters">
            {{ advancedFilters ? '收起插件筛选' : applied.ppid || applied.execution_id ? '插件筛选 · 已启用' : '插件筛选' }}
          </v-btn>
          <v-btn type="submit" color="primary" variant="tonal" :loading="panelLoading">筛选</v-btn>
          <div v-if="advancedFilters" class="settings-fields memory-search-options">
            <v-text-field v-model="filters.ppid" label="插件 PPID" density="compact" hide-details />
            <v-text-field v-model="filters.execution_id" label="执行 ID" density="compact" hide-details />
          </div>
        </v-form>
        <v-alert v-if="panelError" type="error" variant="tonal" density="compact" class="mt-3">{{ panelError }}</v-alert>
      </v-card-text>
      <v-progress-linear v-if="panelLoading" indeterminate aria-label="加载记忆条目" />
      <v-table v-if="items.length" class="scroll-table memory-table memory-items-table" density="compact">
        <thead><tr><th>内容</th><th>类型</th><th>状态</th><th>适用范围</th><th>强度</th><th>来源</th><th>操作</th></tr></thead>
        <tbody>
          <tr v-for="item in items" :key="item.id">
            <td class="memory-content">{{ item.content }}</td>
            <td>
              <div class="text-no-wrap">{{ kindLabels[item.kind] || item.kind }} · {{ item.layer === 'long' ? '长期' : '短期' }}</div>
            </td>
            <td>
              <v-chip variant="tonal" size="x-small" :color="statusColor(item.effective_status || item.status)">{{ statusLabel(item.effective_status || item.status) }}</v-chip>
              <span class="text-caption ms-1">v{{ item.version }}</span>
            </td>
            <td class="memory-audience text-no-wrap">{{ item.subject_user_id || '区域级' }}</td>
            <td class="memory-strength text-no-wrap">
              <span class="mobile-memory-label">强度 </span>{{ item.effective_strength.toFixed(2) }}
              <span class="text-caption text-medium-emphasis">{{ item.pinned_at ? '已固定' : `×${item.reinforcement_count}` }}</span>
            </td>
            <td class="memory-source text-caption">{{ item.plugin_ppid || 'Agent / 管理员' }}<br v-if="item.plugin_execution_id" />{{ item.plugin_execution_id }}</td>
            <td class="memory-item-actions text-no-wrap">
              <v-btn v-if="editable(item)" :icon="item.pinned_at ? 'mdi-pin-off' : 'mdi-pin-outline'" size="small"
                :aria-label="item.pinned_at ? '取消固定记忆' : '固定记忆'" variant="text" :loading="mutation === 'pin:' + item.id"
                @click="togglePin(item)" />
              <v-btn v-if="editable(item) && item.kind !== 'response_strategy'" icon="mdi-pencil-outline" size="small"
                aria-label="纠正记忆" variant="text" @click="openAction('correct', $event, item)" />
              <v-btn v-if="(item.effective_status || item.status) === 'active'" icon="mdi-cancel" size="small" aria-label="禁用记忆" variant="text"
                color="error" @click="openAction('disable', $event, item)" />
            </td>
          </tr>
        </tbody>
      </v-table>
      <div v-else-if="!panelLoading && !panelError" class="memory-empty">当前筛选下没有记忆</div>
      <v-pagination v-if="totalItems > pageSize" v-model="page" :length="Math.ceil(totalItems / pageSize)"
        :total-visible="4" density="compact" class="ma-3" />
    </v-card>

    <SettingsForm v-else-if="panel === 'policy'" title="聊天区域策略" save-label="保存策略" :ready="Boolean(policy)"
      :loading="panelLoading" :saving="mutation === 'policy'" :load-error="panelError" @retry="refresh" @save="savePolicy">
      <MemoryPolicyFields v-if="policy" v-model="policy" />
    </SettingsForm>

    <PluginMemoryPolicies v-else-if="panel === 'plugin-policy'" />

    <v-card v-else-if="panel === 'executions'" variant="outlined" class="settings-card">
      <div class="settings-card-heading">
        <h2>近期执行记录</h2>
        <v-btn variant="text" size="small" prepend-icon="mdi-refresh" :loading="panelLoading" @click="refresh">刷新</v-btn>
      </div>
      <v-alert v-if="panelError" type="error" variant="tonal" density="compact" class="ma-4">{{ panelError }}</v-alert>
      <v-data-table v-else :headers="executionHeaders" :items="executions" :loading="panelLoading" class="scroll-table memory-table"
        density="compact" hide-default-footer :items-per-page="-1" no-data-text="暂无插件执行">
        <template #item.plugin_name="{ item }">{{ item.plugin_name }} <span class="text-caption">{{ item.plugin_version }}</span></template>
        <template #item.status="{ item }"><v-chip variant="tonal" size="small" :color="statusColor(item.status)">{{ statusLabel(item.status) }}</v-chip></template>
        <template #item.started_at="{ item }">{{ areaTime(item.started_at) }}</template>
      </v-data-table>
    </v-card>

    <div v-else-if="panel === 'area-maintenance'">
      <div class="d-flex flex-wrap ga-2 mb-4">
        <v-btn variant="tonal" color="primary" prepend-icon="mdi-database-sync-outline" :loading="mutation === 'rebuild'" @click="rebuildNamespace">重建索引</v-btn>
        <v-btn variant="tonal" color="error" prepend-icon="mdi-delete-outline" @click="openAction('area', $event)">清除区域记忆</v-btn>
      </div>
      <EvidenceTable :key="chatAreaId" :area-id="chatAreaId" />
    </div>

    <v-card v-else-if="panel === 'outbox'" variant="outlined" class="settings-card">
      <div class="settings-card-heading">
        <h2>索引队列</h2>
        <v-btn variant="text" size="small" prepend-icon="mdi-refresh" :loading="panelLoading" @click="refresh">刷新</v-btn>
      </div>
      <v-alert v-if="panelError" type="error" variant="tonal" density="compact" class="ma-4">{{ panelError }}</v-alert>
      <v-data-table v-else :headers="outboxHeaders" :items="outbox" :loading="panelLoading" class="scroll-table memory-table"
        density="compact" hide-default-footer :items-per-page="-1" no-data-text="暂无索引任务">
        <template #item.status="{ item }"><v-chip size="small" variant="tonal" :color="statusColor(item.status)">{{ statusLabel(item.status) }}</v-chip></template>
        <template #item.actions="{ item }">
          <v-btn v-if="item.status !== 'running'" variant="text" color="primary" size="small"
            :loading="mutation === 'outbox:' + item.id" @click="retryOutbox(item.id)">重试</v-btn>
        </template>
      </v-data-table>
    </v-card>

    <v-card v-else variant="outlined" class="settings-card">
      <div class="settings-card-heading">
        <h2>迁移状态</h2>
        <v-btn variant="text" size="small" prepend-icon="mdi-refresh" :loading="panelLoading" @click="refresh">刷新</v-btn>
      </div>
      <v-alert v-if="panelError" type="error" variant="tonal" density="compact" class="ma-4">{{ panelError }}</v-alert>
      <v-card-text v-else-if="migration">
        <v-row>
          <v-col cols="12" md="4" class="migration-info-col">
            <h3 class="text-subtitle-2 mb-2">迁移结果</h3>
            <dl class="settings-details text-body-2">
              <div><dt>历史摘要</dt><dd>{{ migration.imported_legacy_summaries }}</dd></div>
              <div><dt>风格候选</dt><dd>{{ migration.imported_style_candidates }}</dd></div>
              <div><dt>最近迁移</dt><dd>{{ areaTime(migration.last_run?.finished_at || migration.last_run?.started_at) }}</dd></div>
              <div><dt>迁移结果</dt><dd>{{ migration.last_run ? migration.last_run.status === 'completed' ? '完成' : migration.last_run.status === 'running' ? '运行中' : '失败' : '尚未运行' }}</dd></div>
              <div><dt>失败数量</dt><dd>{{ migration.last_run?.failed ?? 0 }}</dd></div>
            </dl>
          </v-col>
          <v-col cols="12" md="4" class="migration-info-col">
            <h3 class="text-subtitle-2 mb-2">记忆形成任务</h3>
            <dl class="settings-details text-body-2">
              <div><dt>待处理</dt><dd>{{ migration.pending_formation }}</dd></div>
              <div><dt>运行中</dt><dd>{{ migration.running_formation }}</dd></div>
            </dl>
          </v-col>
          <v-col cols="12" md="4" class="migration-info-col">
            <h3 class="text-subtitle-2 mb-2">索引队列</h3>
            <dl class="settings-details text-body-2">
              <div><dt>待处理</dt><dd>{{ migration.pending_outbox }}</dd></div>
              <div><dt>运行中</dt><dd>{{ migration.running_outbox }}</dd></div>
              <div><dt>失败</dt><dd>{{ migration.failed_outbox }}</dd></div>
            </dl>
          </v-col>
        </v-row>
      </v-card-text>
      <v-skeleton-loader v-else type="text@4" />
    </v-card>

    <v-dialog v-model="newMemoryOpen" max-width="580" :persistent="mutation === 'add'" aria-labelledby="memory-new-title">
      <v-card>
        <v-form :disabled="mutation === 'add'" @submit.prevent="addItem">
          <v-card-title id="memory-new-title">新增记忆</v-card-title>
          <v-card-text>
            <div class="settings-fields">
              <v-select v-model="draft.kind" label="类型" :items="kindOptions.filter(option => option.value !== 'response_strategy')" />
              <v-select v-model="draft.layer" label="记忆层" :items="layerOptions" />
              <v-text-field v-model.number="draft.subject_user_id" label="成员 QQ（可选）" clearable type="number" />
              <v-text-field v-model="draft.fact_key" label="事实键" />
              <v-text-field v-if="draft.kind === 'state'" v-model.number="draft.ttl_minutes" label="有效期（分钟）"
                type="number" min="1" max="259200" step="1" hint="1–259200 分钟，最多 180 天" persistent-hint />
              <v-textarea v-model="draft.content" label="记忆内容" rows="3" :counter="500" class="settings-span" />
              <v-alert v-if="addError" type="error" variant="tonal" density="compact" class="settings-span">{{ addError }}</v-alert>
            </div>
          </v-card-text>
          <v-card-actions class="justify-end">
            <v-btn variant="text" :disabled="mutation === 'add'" @click="newMemoryOpen = false">取消</v-btn>
            <v-btn type="submit" color="primary" variant="flat" :disabled="!validContent(draft.content) || !validExpiry" :loading="mutation === 'add'">新增</v-btn>
          </v-card-actions>
        </v-form>
      </v-card>
    </v-dialog>

    <v-dialog v-model="actionOpen" :persistent="actionPending" max-width="560" aria-labelledby="memory-action-title" @after-leave="restoreActionFocus">
      <v-card>
        <v-form @submit.prevent="submitAction">
          <v-card-title id="memory-action-title">{{ actionTitle }}</v-card-title>
          <v-card-text>
            <v-textarea v-if="action === 'correct'" v-model="correction" label="纠正后的内容" :counter="500" rows="4"
              :readonly="actionPending" hint="旧内容会作为已取代版本保留。" persistent-hint />
            <p v-else-if="action === 'disable'">禁用后，这条记忆将不再参与召回。</p>
            <p v-else>将遗忘 {{ areaTitle }} 的工作记忆和长期记忆。</p>
            <v-alert v-if="actionError" type="error" variant="tonal" density="compact" class="mt-3">{{ actionError }}</v-alert>
          </v-card-text>
          <v-card-actions class="justify-end">
            <v-btn variant="text" :disabled="actionPending" @click="actionOpen = false">取消</v-btn>
            <v-btn type="submit" variant="flat" :color="action === 'correct' ? 'primary' : 'error'"
              :disabled="action === 'correct' && !validCorrection" :loading="actionPending">
              {{ action === 'correct' ? '保存纠正' : '确认' }}
            </v-btn>
          </v-card-actions>
        </v-form>
      </v-card>
    </v-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatAreaApi, memoryV2Api, type ChatAreaResp, type MemoryV2Item, type MemoryV2Policy } from '@/api'
import { areaTime } from '@/api/chat-area'
import { useToastStore } from '@/stores/toast'
import SettingsForm from '@/components/shared/SettingsForm.vue'
import EvidenceTable from '@/components/memory/EvidenceTable.vue'
import PluginMemoryPolicies from '@/components/memory/PluginMemoryPolicies.vue'
import MemoryPolicyFields from '@/components/memory/MemoryPolicyFields.vue'

type Section = 'area' | 'plugins' | 'maintenance'
type Panel = 'items' | 'policy' | 'plugin-policy' | 'executions' | 'area-maintenance' | 'outbox' | 'migration'
type MemoryAction = 'correct' | 'disable' | 'area'

interface ExecutionRow {
  id: string
  plugin_name: string
  plugin_version: string
  entry: string
  status: string
  started_at: string
}
interface OutboxRow {
  id: string
  namespace: string
  operation: string
  status: string
  attempts: number
}
interface MigrationStatus {
  last_run?: { started_at: string; finished_at?: string; status: string; failed: number }
  imported_legacy_summaries: number
  imported_style_candidates: number
  pending_formation: number
  running_formation: number
  pending_outbox: number
  running_outbox: number
  failed_outbox: number
}

const props = defineProps<{ areaId?: string }>()
const toast = useToastStore()
const route = useRoute()
const router = useRouter()

const sections: { value: Section; title: string; icon: string }[] = [
  { value: 'area', title: '区域记忆', icon: 'mdi-forum-outline' },
  { value: 'plugins', title: '插件记忆', icon: 'mdi-puzzle-outline' },
  { value: 'maintenance', title: '索引维护', icon: 'mdi-database-cog-outline' },
]
const areaMaintenance = { value: 'area-maintenance', title: '区域维护' } as const
const subpanels: Record<Section, { value: Panel; title: string }[]> = {
  area: [{ value: 'items', title: '记忆条目' }, { value: 'policy', title: '区域策略' }],
  plugins: [{ value: 'plugin-policy', title: '插件策略' }, { value: 'executions', title: '执行记录' }],
  maintenance: [areaMaintenance, { value: 'outbox', title: '索引队列' }, { value: 'migration', title: '迁移状态' }],
}
const section = computed<Section>(() => props.areaId ? 'area' :
  sections.find(item => item.value === route.query.memorySection)?.value ?? 'area')
const panels = computed(() => props.areaId ? [...subpanels.area, areaMaintenance] : subpanels[section.value])
const panel = computed<Panel>(() => panels.value.find(item => item.value === route.query.memoryPanel)?.value ?? panels.value[0].value)
const requiresArea = computed(() => section.value === 'area' || panel.value === 'executions' || panel.value === 'area-maintenance')

const areas = ref<{ title: string; value: string }[]>([])
const areasLoading = ref(false)
const areasError = ref('')
const chatAreaId = computed(() => props.areaId || areas.value.find(item => item.value === route.query.memoryArea)?.value || areas.value[0]?.value || '')
const areaTitle = computed(() => areas.value.find(item => item.value === chatAreaId.value)?.title ?? '当前聊天区域')
const queryArea = computed(() => requiresArea.value ? chatAreaId.value : '')
const panelLoading = ref(false)
const panelError = ref('')
const refreshKey = ref(0)
const mutation = ref('')

function switchSection(value: unknown) {
  if (!sections.some(item => item.value === value) || value === section.value) return
  void router.push({ query: { ...route.query, memorySection: value === 'area' ? undefined : String(value), memoryPanel: undefined } })
}

function switchPanel(value: unknown) {
  if (!panels.value.some(item => item.value === value) || value === panel.value) return
  void router.push({ query: { ...route.query, memoryPanel: value === panels.value[0].value ? undefined : String(value) } })
}

function switchArea(value: string | null) {
  if (!value || value === chatAreaId.value) return
  void router.push({ query: { ...route.query, memoryArea: value } })
}

async function loadAreas() {
  if (areasLoading.value) return
  areasLoading.value = true
  areasError.value = ''
  try {
    const { data } = await chatAreaApi.list()
    areas.value = (data.data ?? []).map((area: ChatAreaResp) => ({
      title: `${area.area_type === 'group' ? '群聊' : '私聊'} ${area.target_id}`, value: area.id,
    }))
  } catch {
    areasError.value = '加载聊天区域失败'
  } finally {
    areasLoading.value = false
  }
}

const kindLabels: Record<string, string> = {
  fact: '事实', profile: '画像', episode: '事件', relationship: '关系', state: '状态',
  group_culture: '群文化', legacy_summary: '历史摘要', response_strategy: '应答策略',
}
const statusLabels: Record<string, string> = {
  candidate: '候选', active: '生效', superseded: '已取代', disabled: '已禁用', dormant: '沉眠', expired: '已过期',
  pending: '待处理', running: '运行中', failed: '失败', completed: '完成', succeeded: '成功', canceled: '已取消',
}
const kindOptions = Object.entries(kindLabels).map(([value, title]) => ({ value, title }))
const statusOptions = ['candidate', 'active', 'superseded', 'disabled', 'dormant', 'expired'].map(value => ({
  value, title: statusLabel(value),
}))
const outputOptions = [{ title: '写入工作记忆', value: 'working' }, { title: '不记录', value: 'none' }]
const longTermOptions = [{ title: '插件显式提交', value: 'explicit' }, { title: '允许提取', value: 'extract' }]
const layerOptions = [{ title: '短期', value: 'short' }, { title: '长期', value: 'long' }]
const executionHeaders = [
  { title: '插件', key: 'plugin_name' }, { title: '入口', key: 'entry' },
  { title: '状态', key: 'status' }, { title: '时间', key: 'started_at' }, { title: '执行 ID', key: 'id' },
]
const outboxHeaders = [
  { title: '命名空间', key: 'namespace' }, { title: '操作', key: 'operation' },
  { title: '状态', key: 'status' }, { title: '尝试次数', key: 'attempts' }, { title: '', key: 'actions', sortable: false },
]

const advancedFilters = ref(false)
const filters = ref({ kind: null as string | null, status: null as string | null, ppid: '', execution_id: '' })
const applied = ref({ ...filters.value })
const page = ref(1)
const pageSize = 20
const items = ref<MemoryV2Item[]>([])
const totalItems = ref(0)
const policy = ref<MemoryV2Policy>()
const executions = ref<ExecutionRow[]>([])
const outbox = ref<OutboxRow[]>([])
const migration = ref<MigrationStatus>()
const emptyDraft = () => ({ kind: 'fact', layer: 'long' as 'long' | 'short', subject_user_id: null as number | null, fact_key: '', content: '', ttl_minutes: 60 })
const draft = ref(emptyDraft())
const validExpiry = computed(() => draft.value.kind !== 'state' || (
  Number.isInteger(draft.value.ttl_minutes) && draft.value.ttl_minutes >= 1 && draft.value.ttl_minutes <= 259200
))
const newMemoryOpen = ref(false)
const addError = ref('')

function statusLabel(status: string) {
  return statusLabels[status] || status
}

function statusColor(status: string) {
  if (['active', 'completed', 'succeeded'].includes(status)) return 'success'
  if (status === 'failed') return 'error'
  if (['pending', 'candidate', 'dormant'].includes(status)) return 'warning'
  return status === 'running' ? 'primary' : 'secondary'
}

function editable(item: MemoryV2Item) {
  const status = item.effective_status || item.status
  return status === 'active' || status === 'dormant'
}

function validContent(value: string) {
  const content = value.trim()
  return content.length > 0 && Array.from(content).length <= 500
}

function refresh() {
  refreshKey.value++
}

function applyFilters() {
  applied.value = { ...filters.value, ppid: filters.value.ppid.trim(), execution_id: filters.value.execution_id.trim() }
  page.value = 1
  refresh()
}

watch(chatAreaId, () => {
  page.value = 1
  items.value = []
  totalItems.value = 0
  policy.value = undefined
  executions.value = []
  newMemoryOpen.value = false
  draft.value = emptyDraft()
}, { flush: 'sync' })

watch([panel, queryArea, refreshKey, page], async ([selected, area, , selectedPage], previous, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  panelError.value = ''
  panelLoading.value = false
  if ((requiresArea.value && !area) || (selected === 'area-maintenance' || selected === 'plugin-policy')) return
  if (previous[0] !== selected) {
    policy.value = undefined
    executions.value = []
  }
  panelLoading.value = true
  try {
    switch (selected) {
      case 'items': {
        const { data } = await memoryV2Api.list({ chat_area_id: area, ...applied.value, limit: pageSize, offset: (selectedPage - 1) * pageSize })
        if (current) {
          items.value = data.data?.list ?? []
          totalItems.value = data.data?.total ?? items.value.length
          const lastPage = Math.max(1, Math.ceil(totalItems.value / pageSize))
          if (selectedPage > lastPage) page.value = lastPage
        }
        break
      }
      case 'policy': {
        const { data } = await memoryV2Api.getPolicy(area)
        if (current) policy.value = data.data
        break
      }
      case 'executions': {
        const { data } = await memoryV2Api.pluginExecutions({ chat_area_id: area, limit: 20 })
        if (current) executions.value = data.data?.list ?? []
        break
      }
      case 'outbox': {
        const { data } = await memoryV2Api.outbox({ limit: 30 })
        if (current) outbox.value = data.data ?? []
        break
      }
      case 'migration': {
        const { data } = await memoryV2Api.status()
        if (current) migration.value = data.data
        break
      }
    }
  } catch (error) {
    if (current) panelError.value = error instanceof Error ? error.message : '加载失败'
  } finally {
    if (current) panelLoading.value = false
  }
}, { immediate: true })

async function write(key: string, operation: () => Promise<unknown>, success: string, showError = (message: string) => toast.error(message)) {
  if (mutation.value) return false
  mutation.value = key
  try {
    await operation()
    toast.success(success)
    return true
  } catch (error) {
    showError(error instanceof Error ? error.message : '操作失败，可重试')
    return false
  } finally {
    mutation.value = ''
  }
}

async function savePolicy() {
  const area = chatAreaId.value
  const draft = policy.value
  if (!area || !draft || panelLoading.value) return
  await write('policy', () => memoryV2Api.savePolicy(area, { ...draft }), '策略已保存')
}

async function addItem() {
  const area = chatAreaId.value
  if (!area || !validContent(draft.value.content) || !validExpiry.value) return
  addError.value = ''
  const added = await write('add', () => memoryV2Api.add({
    kind: draft.value.kind, layer: draft.value.layer, fact_key: draft.value.fact_key,
    subject_user_id: draft.value.subject_user_id || undefined,
    expires_at: draft.value.kind === 'state' ? new Date(Date.now() + draft.value.ttl_minutes * 60000).toISOString() : undefined,
    content: draft.value.content.trim(), scope: 'chat_area', chat_area_id: area, confidence: 1, importance: 0.5,
  }), '记忆已新增', message => { addError.value = message })
  if (added && area === chatAreaId.value) {
    newMemoryOpen.value = false
    draft.value = emptyDraft()
    refresh()
  }
}

async function togglePin(item: MemoryV2Item) {
  if (await write('pin:' + item.id, () => memoryV2Api.pin(item.id, !item.pinned_at), item.pinned_at ? '已取消固定' : '已固定记忆')) refresh()
}

async function rebuildNamespace() {
  if (!chatAreaId.value) return
  await write('rebuild', () => memoryV2Api.rebuild(chatAreaId.value), '已加入重建队列')
}

async function retryOutbox(id: string) {
  if (await write('outbox:' + id, () => memoryV2Api.retryOutbox(id), '任务已重新排队')) refresh()
}

const itemHeading = ref<HTMLElement>()
const action = ref<MemoryAction>('correct')
const actionOpen = ref(false)
const actionError = ref('')
const actionPending = computed(() => mutation.value === 'memory-action')
const correction = ref('')
const actionItem = ref<MemoryV2Item>()
let actionTrigger: HTMLElement | undefined
const actionTitle = computed(() => ({
  correct: '纠正记忆', disable: '禁用记忆', area: '遗忘聊天区域',
})[action.value])
const validCorrection = computed(() => validContent(correction.value) && correction.value.trim() !== actionItem.value?.content.trim())

function openAction(kind: MemoryAction, event?: MouseEvent, item?: MemoryV2Item) {
  actionTrigger = (event?.currentTarget ?? document.activeElement) as HTMLElement | undefined
  action.value = kind
  actionItem.value = item
  correction.value = item?.content ?? ''
  actionError.value = ''
  actionOpen.value = true
}

function restoreActionFocus() {
  if (actionTrigger?.isConnected) actionTrigger.focus()
  else itemHeading.value?.focus()
}

async function submitAction() {
  if (actionPending.value) return
  const item = actionItem.value
  const area = chatAreaId.value
  const kind = action.value
  let operation: (() => Promise<unknown>) | undefined
  if (kind === 'correct' && item && validCorrection.value) operation = () => memoryV2Api.correct(item.id, correction.value.trim())
  if (kind === 'disable' && item) operation = () => memoryV2Api.disable(item.id)
  if (kind === 'area' && area) operation = () => memoryV2Api.forget(area)
  if (!operation) return
  const messages = { correct: '记忆已纠正', disable: '记忆已禁用', area: '聊天区域记忆已遗忘' }
  actionError.value = ''
  if (await write('memory-action', operation, messages[kind], message => { actionError.value = message })) {
    actionOpen.value = false
    refresh()
  }
}

onMounted(() => { if (!props.areaId) void loadAreas() })
</script>

<style scoped>
.memory-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 12px 20px;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
}
.memory-toolbar .settings-area-select { flex: 0 1 340px; max-width: 100%; }
.memory-subtabs { max-width: 100%; }
.memory-search-options { flex: 1 0 100%; gap: 12px; }
.memory-subtabs :deep(.v-tab) { min-inline-size: 0; }
.memory-table { border: 0; }
.memory-content {
  min-width: 180px;
  max-width: 480px;
  padding-block: 10px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.mobile-memory-label { display: none; }
.memory-strength > span:last-child { display: block; }
.memory-empty {
  padding: 28px 16px;
  color: rgb(var(--v-theme-on-surface-variant));
  text-align: center;
}
.persona-content { white-space: pre-wrap; overflow-wrap: anywhere; padding-block: 6px; }
.maintenance-actions { display: grid; gap: 12px; }
.maintenance-actions > div { display: flex; align-items: center; flex-wrap: wrap; justify-content: space-between; gap: 8px; }
.migration-info-col + .migration-info-col { border-inline-start: 1px solid rgba(var(--v-theme-on-surface), 0.12); }
@media (max-width: 959px) { .migration-info-col + .migration-info-col { border-inline-start: 0; border-top: 1px solid rgba(var(--v-theme-on-surface), 0.12); } }

@media (max-width: 600px) {
  .memory-primary :deep(.v-tab) { flex: 1 0 auto; min-width: 0; padding-inline: 7px; }
  .memory-primary :deep(.v-btn__prepend) { display: none; }
  .memory-filters > .v-input { flex-basis: 130px; }
  .memory-toolbar .settings-area-select { flex-basis: 100%; }
  .memory-items-table :deep(.v-table__wrapper > table) { min-inline-size: 0; }
  .memory-items-table :deep(thead) {
    position: absolute;
    width: 1px;
    height: 1px;
    clip-path: inset(50%);
    overflow: hidden;
  }
  .memory-items-table :deep(tbody > tr) {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 4px 10px;
    padding: 12px 14px;
    border-top: 1px solid rgba(var(--v-theme-on-surface), 0.12);
  }
  .memory-items-table :deep(.v-table__wrapper > table > tbody > tr > td) {
    display: block;
    border: 0;
    height: auto;
    padding: 0;
    min-width: 0;
  }
  .memory-items-table :deep(.v-table__wrapper > table > tbody > tr:not(:last-child) > td) {
    border-bottom: 0;
  }
  .memory-content { grid-column: 1 / -1; font-size: 0.95rem; }
  .memory-source { overflow-wrap: anywhere; }
  .memory-item-actions { grid-column: 1 / -1; justify-self: end; }
  .memory-items-table :deep(td.memory-item-actions:empty) { display: none; }
  .memory-strength > span:last-child,
  .mobile-memory-label { display: inline; }
  .memory-strength > span:last-child { margin-inline-start: 4px; }
}
</style>
