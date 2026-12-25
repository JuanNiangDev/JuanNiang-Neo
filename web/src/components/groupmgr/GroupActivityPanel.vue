<template>
  <div class="activity-panel">
    <v-card rounded="lg" elevation="1" class="mb-4">
      <v-card-item title="主动活跃策略">
        <template #append><v-chip size="small" :color="draft.enabled ? 'success' : 'secondary'">{{ draft.enabled ? '已启用' : '已停用' }}</v-chip></template>
      </v-card-item>
      <v-form :disabled="saving || configLoading" @submit.prevent="save">
        <v-card-text>
          <v-row>
            <v-col cols="12" md="6">
              <v-switch v-model="draft.enabled" label="启用活跃群聊" color="primary" hide-details class="mb-3" />
              <v-text-field v-model.number="draft.idle_minutes" label="无人发言时长（分钟）" type="number" min="1" max="43200" hint="同一轮沉默只执行一次，成员再次发言后重新计时。" persistent-hint />
            </v-col>
            <v-col cols="12" md="6">
              <v-switch v-model="draft.quiet_enabled" label="启用免打扰（北京时间）" color="primary" hide-details class="mb-3" />
              <div class="quiet-times"><v-text-field v-model="draft.quiet_start" label="开始时间" type="time" :disabled="!draft.quiet_enabled" /><v-text-field v-model="draft.quiet_end" label="结束时间" type="time" :disabled="!draft.quiet_enabled" /></div>
            </v-col>
            <v-col cols="12">
              <v-combobox v-model="excluded" :items="groupOptions" item-title="title" item-value="value" :return-object="true" label="排除群聊" multiple chips closable-chips clearable hint="搜索群名或群号，也可以输入群号后按回车。独立于违规检测排除名单。" persistent-hint />
            </v-col>
            <v-col cols="12"><v-textarea v-model="draft.extra_prompt" label="附加提示词" rows="3" auto-grow counter="4000" hint="仅用于主动轮次，不改变人格和工具权限。留空使用默认策略。" persistent-hint /></v-col>
          </v-row>
          <v-alert v-if="configError" type="error" variant="tonal" density="compact" class="mt-4">{{ configError }}</v-alert>
          <v-alert v-if="saved" type="success" variant="tonal" density="compact" class="mt-4">设置已保存</v-alert>
        </v-card-text>
        <v-card-actions class="px-4 pb-4 justify-end"><v-btn variant="text" :disabled="saving" :loading="configLoading" @click="loadConfig">恢复已保存设置</v-btn><v-btn type="submit" color="primary" variant="tonal" :loading="saving" :disabled="configLoading">保存设置</v-btn></v-card-actions>
      </v-form>
    </v-card>

    <v-expansion-panels class="mb-4"><v-expansion-panel title="群聊活动状态"><v-expansion-panel-text>
      <div class="d-flex justify-end mb-2"><v-btn variant="text" prepend-icon="mdi-refresh" :loading="groupsLoading" @click="loadGroups">刷新状态</v-btn></div>
      <v-alert v-if="groupsError" type="error" variant="tonal" density="compact" class="mb-3">{{ groupsError }}</v-alert>
      <div class="table-scroll"><v-data-table :headers="groupHeaders" :items="groups" :loading="groupsLoading" density="compact" no-data-text="暂无已发现群聊">
        <template #item.group_name="{ item }"><div>{{ item.group_name || '未命名群' }}</div><span class="text-caption text-medium-emphasis">{{ item.group_id }}</span></template>
        <template #item.last_member_at="{ item }">{{ fmtTime(item.last_member_at) }}<span v-if="!item.last_member_at" class="text-caption text-medium-emphasis">从 {{ fmtTime(item.observed_from) }} 开始观察</span></template>
        <template #item.status="{ item }"><v-chip size="small" variant="tonal" :color="groupStatusColor(item.status)">{{ groupStatus(item.status) }}</v-chip></template>
      </v-data-table></div>
    </v-expansion-panel-text></v-expansion-panel></v-expansion-panels>

    <v-expansion-panels><v-expansion-panel title="主动发送记录"><v-expansion-panel-text>
      <div class="d-flex justify-end mb-2"><v-btn variant="text" prepend-icon="mdi-refresh" :loading="recordsLoading" @click="loadRecords">刷新</v-btn></div>
        <v-form @submit.prevent="applyFilters"><div class="record-filters">
          <v-autocomplete v-model="filter.group_id" label="群聊" :items="groupOptions" clearable density="compact" hide-details />
          <v-select v-model="filter.status" label="状态" :items="recordStatusOptions" clearable density="compact" hide-details />
          <v-text-field v-model="filter.from" label="开始日期" type="date" density="compact" hide-details />
          <v-text-field v-model="filter.through" label="结束日期" type="date" density="compact" hide-details />
          <v-btn type="submit" color="primary" variant="tonal">筛选</v-btn>
        </div></v-form>
        <v-alert v-if="recordsError" type="error" variant="tonal" density="compact" class="my-3">{{ recordsError }}</v-alert>
      <div class="table-scroll"><v-data-table-server class="activity-records" :headers="recordHeaders" :items="records" :items-length="total" :loading="recordsLoading" :page="page" :items-per-page="pageSize" density="compact" no-data-text="暂无主动发送记录" hide-default-footer>
        <template #item.group_name="{ item }"><div>{{ item.group_name || '未命名群' }}</div><span class="text-caption text-medium-emphasis">{{ item.group_id }}</span></template>
        <template #item.last_member_at="{ item }">{{ fmtTime(item.last_member_at) }}</template>
        <template #item.started_at="{ item }">{{ fmtTime(item.started_at) }}</template>
        <template #item.status="{ item }"><v-chip size="small" variant="tonal" :color="recordStatusColor(item.status)">{{ recordStatus(item.status) }}</v-chip></template>
        <template #item.content="{ item }"><span class="record-summary">{{ item.forgotten ? '证据已撤销' : item.content || '—' }}</span></template>
        <template #item.actions="{ item }"><v-btn size="small" variant="text" color="primary" @click="openDetail(item)">详情</v-btn></template>
      </v-data-table-server></div>
      <div class="d-flex flex-wrap align-center justify-space-between pa-3"><span class="text-caption text-medium-emphasis">共 {{ total }} 条</span><v-pagination v-if="total > pageSize" v-model="page" :length="Math.ceil(total / pageSize)" :total-visible="4" density="compact" @update:model-value="loadRecords" /></div>
    </v-expansion-panel-text></v-expansion-panel></v-expansion-panels>

    <v-dialog v-model="detailOpen" max-width="680" content-class="activity-detail-dialog" transition="dialog-right-transition" scrollable aria-label="主动轮次详情">
      <v-card rounded="0" class="h-100" role="dialog" aria-label="主动轮次详情" aria-modal="true">
      <div class="d-flex align-center pa-4"><h2 class="text-h6">主动轮次详情</h2><v-spacer /><v-btn icon="mdi-close" variant="text" aria-label="关闭主动轮次详情" @click="detailOpen = false" /></div><v-divider />
      <v-progress-linear v-if="detailLoading" indeterminate color="primary" />
      <v-card-text class="pa-4">
        <v-alert v-if="detailError" type="error" variant="tonal" density="compact">{{ detailError }}</v-alert>
        <template v-if="detail">
          <dl class="detail-list"><div><dt>群聊</dt><dd>{{ detail.group_name || '未命名群' }} · {{ detail.group_id }}</dd></div><div><dt>最后发言</dt><dd>{{ fmtTime(detail.last_member_at) }}</dd></div><div><dt>触发时间</dt><dd>{{ fmtTime(detail.started_at) }}</dd></div><div><dt>状态</dt><dd><v-chip size="small" :color="recordStatusColor(detail.status)">{{ recordStatus(detail.status) }}</v-chip></dd></div><div><dt>Token</dt><dd>{{ detail.token_count }}</dd></div><div><dt>交互 ID</dt><dd>{{ detail.interaction_id || '—' }}</dd></div><div><dt>OneBot 消息 ID</dt><dd>{{ detail.message_id || '—' }}</dd></div></dl>
          <h3 class="text-subtitle-1 mt-6 mb-2">实际发送内容</h3><p class="detail-content">{{ detail.forgotten ? '证据已撤销，正文不可查看' : detail.content || '无成功发送内容' }}</p>
          <v-alert v-if="detail.error" type="warning" variant="tonal" density="compact" class="my-4">{{ detail.error }}</v-alert>
          <h3 class="text-subtitle-1 mt-6 mb-3">执行与投递</h3>
          <v-timeline class="activity-timeline" v-if="detail.audit?.events?.length" side="end" density="compact" align="start">
            <v-timeline-item v-for="(event, i) in detail.audit.events" :key="event.id || i" dot-color="primary" size="x-small"><div class="text-body-2 font-weight-medium">{{ event.name || event.kind }} <v-chip v-if="event.status" size="x-small" class="ml-1">{{ event.status }}</v-chip></div><div class="text-caption text-medium-emphasis mb-1">{{ fmtTime(event.created_at) }}</div><p v-if="event.forgotten" class="text-body-2">证据已撤销</p><p v-else class="detail-content text-body-2">{{ event.content || event.result || (event.redacted ? '正文已脱敏' : '') }}</p></v-timeline-item>
          </v-timeline><p v-else class="text-body-2 text-medium-emphasis">暂无执行明细</p>
        </template>
      </v-card-text>
      </v-card>
    </v-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { groupMgrApi, type GroupActivityConfig, type GroupActivityState, type GroupActivityRecord } from '@/api'

type GroupChoice = { title: string; value: number }
const draft = ref<GroupActivityConfig>({ enabled: false, idle_minutes: 120, quiet_enabled: true, quiet_start: '23:00', quiet_end: '09:00', excluded_groups: [], extra_prompt: '' })
const excluded = ref<Array<GroupChoice | string>>([])
const groups = ref<GroupActivityState[]>([]), records = ref<GroupActivityRecord[]>([])
const configLoading = ref(false), groupsLoading = ref(false), recordsLoading = ref(false), saving = ref(false), saved = ref(false)
const configError = ref(''), groupsError = ref(''), recordsError = ref('')
const filter = ref<{ status: string | null; group_id: number | null; from: string; through: string }>({ status: null, group_id: null, from: '', through: '' })
const page = ref(1), pageSize = 20, total = ref(0)
const detailOpen = ref(false), detailLoading = ref(false), detailError = ref(''), detail = ref<GroupActivityRecord>()
let recordsSeq = 0, detailSeq = 0, mounted = true
const groupOptions = computed(() => groups.value.filter(g => g.present).map(g => ({ title: `${g.group_name || '未命名群'} (${g.group_id})`, value: g.group_id })))
const groupHeaders = [{ title: '群聊', key: 'group_name' }, { title: '最近成员发言', key: 'last_member_at' }, { title: '状态', key: 'status' }]
const recordHeaders = [{ title: '群聊', key: 'group_name' }, { title: '最后发言', key: 'last_member_at' }, { title: '触发时间', key: 'started_at' }, { title: '状态', key: 'status' }, { title: '发送摘要', key: 'content' }, { title: 'Token', key: 'token_count' }, { title: '', key: 'actions' }].map(h => ({ ...h, sortable: false }))
const recordStatusOptions = [{ title: '运行中', value: 'running' }, { title: '已发送', value: 'sent' }, { title: '静默', value: 'silent' }, { title: '已取消', value: 'canceled' }, { title: '失败', value: 'failed' }, { title: '投递未知', value: 'unknown' }]
const message = (e: unknown, fallback: string) => e instanceof Error ? e.message : fallback
async function loadConfig() {
  if (saving.value) return
  configLoading.value = true; configError.value = ''; saved.value = false
  try { const data = (await groupMgrApi.activityConfig()).data.data; if (!mounted) return; draft.value = { ...data, excluded_groups: [...data.excluded_groups] }; excluded.value = data.excluded_groups.map((id: number) => groupOptions.value.find(g => g.value === id) || { title: String(id), value: id }) }
  catch (e) { if (mounted) configError.value = message(e, '设置加载失败') }
  finally { if (mounted) configLoading.value = false }
}
async function loadGroups() {
  groupsLoading.value = true; groupsError.value = ''
  try { const data = (await groupMgrApi.activityGroups()).data.data; if (mounted) { groups.value = data || []; excluded.value = excluded.value.map(g => typeof g === 'string' ? g : groupOptions.value.find(option => option.value === g.value) || g) } }
  catch (e) { if (mounted) groupsError.value = message(e, '群状态加载失败') }
  finally { if (mounted) groupsLoading.value = false }
}
async function save() {
  if (saving.value) return
  configError.value = ''; saved.value = false
  const ids = excluded.value.map(g => typeof g === 'string' ? Number(g.trim()) : g.value)
  if (ids.some(id => !Number.isSafeInteger(id) || id <= 0)) { configError.value = '排除群号需为正整数'; return }
  if (!Number.isInteger(draft.value.idle_minutes) || draft.value.idle_minutes < 1 || draft.value.idle_minutes > 43200) { configError.value = '沉默时长需在 1–43200 分钟之间'; return }
  if ([...draft.value.extra_prompt].length > 4000) { configError.value = '附加提示词不能超过 4000 字'; return }
  if (draft.value.quiet_enabled && (!draft.value.quiet_start || !draft.value.quiet_end || draft.value.quiet_start === draft.value.quiet_end)) { configError.value = '请填写不同的免打扰开始和结束时间'; return }
  saving.value = true
  try { const data = (await groupMgrApi.saveActivityConfig({ ...draft.value, excluded_groups: [...new Set(ids)] })).data.data; if (!mounted) return; draft.value = data; saved.value = true; void loadGroups(); void loadRecords() }
  catch (e) { if (mounted) configError.value = message(e, '保存失败') }
  finally { if (mounted) saving.value = false }
}
function applyFilters() { page.value = 1; void loadRecords() }
async function loadRecords() {
  const seq = ++recordsSeq
  recordsLoading.value = true; recordsError.value = ''
  try {
    const from = filter.value.from ? new Date(`${filter.value.from}T00:00:00+08:00`) : undefined
    const through = filter.value.through ? new Date(`${filter.value.through}T00:00:00+08:00`) : undefined
    if (through) through.setTime(through.getTime() + 86400000)
    if (from && through && from >= through) throw new Error('结束日期不能早于开始日期')
    const r = await groupMgrApi.activityRecords({ status: filter.value.status || undefined, group_id: filter.value.group_id || undefined, from: from?.toISOString(), through: through?.toISOString(), limit: pageSize, offset: (page.value - 1) * pageSize })
    if (!mounted || seq !== recordsSeq) return
    records.value = r.data.data?.list || []; total.value = r.data.data?.total || 0
  } catch (e) { if (mounted && seq === recordsSeq) recordsError.value = message(e, '记录加载失败') }
  finally { if (mounted && seq === recordsSeq) recordsLoading.value = false }
}
async function openDetail(row: GroupActivityRecord) {
  const seq = ++detailSeq; detail.value = undefined; detailError.value = ''; detailLoading.value = true; detailOpen.value = true
  try { const data = (await groupMgrApi.activityRecord(row.id)).data.data; if (mounted && seq === detailSeq) detail.value = data }
  catch (e) { if (mounted && seq === detailSeq) detailError.value = message(e, '详情加载失败') }
  finally { if (mounted && seq === detailSeq) detailLoading.value = false }
}
function fmtTime(v?: string) { return v ? new Date(v).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }) : '—' }
function groupStatus(v: string) { return ({ waiting: '等待沉默', busy: '正常聊天优先', running: '运行中', cycle_done: '本轮已触发', quiet: '免打扰', excluded: '已排除', disabled: '已停用', offline: 'Adapter 离线', unavailable: 'Agent 未就绪', left: '已退群' } as Record<string, string>)[v] || v }
function groupStatusColor(v: string) { return v === 'running' ? 'primary' : v === 'waiting' ? 'success' : v === 'offline' || v === 'unavailable' ? 'error' : v === 'excluded' || v === 'disabled' ? 'secondary' : 'warning' }
function recordStatus(v: string) { return recordStatusOptions.find(x => x.value === v)?.title || v }
function recordStatusColor(v: string) { return v === 'sent' ? 'success' : v === 'running' ? 'primary' : v === 'failed' || v === 'unknown' ? 'error' : v === 'canceled' ? 'secondary' : 'warning' }
onMounted(() => { void loadGroups(); void loadConfig(); void loadRecords() })
onBeforeUnmount(() => { mounted = false; ++recordsSeq; ++detailSeq })
</script>

<style scoped>
.activity-panel { min-width: 0; }
.quiet-times { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.record-filters { display: grid; grid-template-columns: minmax(150px, 2fr) repeat(3, minmax(130px, 1fr)) auto; gap: 12px; align-items: center; margin-bottom: 16px; }
.table-scroll { max-width: 100%; overflow-x: auto; }
.activity-records :deep(table) { min-width: 1080px; }
.record-summary { display: block; max-width: 280px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

.activity-timeline { height: auto; grid-auto-rows: min-content; align-content: start; }
.detail-list { margin: 0; }
.detail-list > div { display: grid; grid-template-columns: 110px minmax(0, 1fr); gap: 12px; padding: 10px 0; border-bottom: 1px solid rgba(var(--v-border-color), var(--v-border-opacity)); }
.detail-list dt { color: rgb(var(--v-theme-on-surface-variant)); }
.detail-list dd { margin: 0; overflow-wrap: anywhere; }
.detail-content { white-space: pre-wrap; overflow-wrap: anywhere; }
@media (max-width: 1050px) { .record-filters { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 600px) { .quiet-times { gap: 12px; } .record-filters { grid-template-columns: minmax(0, 1fr); } .detail-list > div { grid-template-columns: 88px minmax(0, 1fr); } }
</style>

<style>
.activity-detail-dialog { position: fixed; right: 0; top: 0; margin: 0 !important; height: 100dvh; width: min(680px, 100vw) !important; max-height: 100% !important; max-width: min(680px, 100vw) !important; }
</style>
