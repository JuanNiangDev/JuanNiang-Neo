<template>
  <v-card variant="outlined" class="settings-card">
    <div class="settings-card-heading"><h2>原文证据</h2></div>
    <v-card-text>
      <v-form class="page-filters mb-0" @submit.prevent="apply">
        <v-select v-model="draft.source" :items="sources" label="来源" density="compact" hide-details />
        <v-select v-model="draft.status" :items="states" label="撤销状态" density="compact" hide-details />
        <v-text-field v-model="draft.from" type="date" label="开始日期" density="compact" hide-details />
        <v-text-field v-model="draft.end" type="date" label="结束日期" density="compact" hide-details />
        <v-btn type="submit" variant="tonal" color="primary" :loading="loading">查询</v-btn>
      </v-form>
      <v-alert v-if="error" type="error" variant="tonal" density="compact" class="mt-3">{{ error }}</v-alert>
    </v-card-text>
    <v-data-table :headers="headers" :items="items" :loading="loading" class="scroll-table evidence-table" hide-default-footer
      :items-per-page="-1" no-data-text="暂无原文证据">
      <template #item.created_at="{ item }">{{ areaTime(item.created_at) }}</template>
      <template #item.source="{ item }">{{ sourceText(item.source) }}</template>
      <template #item.content="{ item }">
        <div class="evidence-preview">{{ item.forgotten_at ? '原文已撤销' : item.redacted ? '仅保留元数据' : item.content || '—' }}</div>
      </template>
      <template #item.forgotten_at="{ item }"><v-chip size="small" variant="tonal" :color="item.forgotten_at ? 'secondary' : 'success'">{{ item.forgotten_at ? '已撤销' : '可用' }}</v-chip></template>
      <template #item.actions="{ item }"><div class="d-flex text-no-wrap">
        <v-btn variant="text" size="small" color="primary" @click="show(item.id)">查看</v-btn>
        <v-btn variant="text" size="small" color="error" :disabled="Boolean(item.forgotten_at)" @click="target = item">撤销</v-btn>
      </div></template>
    </v-data-table>
    <v-pagination v-if="total > limit" v-model="page" :length="Math.ceil(total / limit)" :total-visible="4" class="ma-3" />

    <v-dialog v-model="detailOpen" max-width="720" aria-labelledby="evidence-detail-title">
      <v-card>
        <v-card-title class="d-flex align-center"><span id="evidence-detail-title">原文证据详情</span><v-spacer />
          <v-btn icon="mdi-close" aria-label="关闭原文详情" variant="text" @click="detailOpen = false" />
        </v-card-title>
        <v-card-text>
          <v-progress-linear v-if="detailLoading" indeterminate />
          <v-alert v-else-if="detailError" type="error" variant="tonal">{{ detailError }}</v-alert>
          <template v-else-if="detail">
            <dl class="settings-details mb-4">
              <div><dt>ID</dt><dd>{{ detail.id }}</dd></div>
              <div><dt>来源</dt><dd>{{ sourceText(detail.source) }} · {{ detail.source_ref || '—' }}</dd></div>
              <div><dt>用户 / 角色</dt><dd>{{ detail.user_id }} / {{ detail.role }}</dd></div>
              <div><dt>时间</dt><dd>{{ areaTime(detail.created_at) }}</dd></div>
              <div><dt>派生记忆关联数</dt><dd>{{ detail.referenced_count }}</dd></div>
            </dl>
            <p class="evidence-content">{{ detail.forgotten_at ? '原文已撤销' : detail.redacted ? '仅保留元数据' : detail.content || '—' }}</p>
            <pre v-if="detail.tool_summary && !detail.forgotten_at" class="evidence-content mt-4">{{ detail.tool_summary }}</pre>
          </template>
        </v-card-text>
      </v-card>
    </v-dialog>

    <v-dialog :model-value="Boolean(target)" max-width="480" :persistent="revoking" @update:model-value="value => { if (!value) target = undefined }">
      <v-card>
        <v-card-title>撤销原文证据</v-card-title>
        <v-card-text>
          证据 #{{ target?.id }} 的正文会被清除，仅由这条原文支持的派生记忆与工作摘要将失效。
          <v-alert v-if="revokeError" type="error" variant="tonal" density="compact" class="mt-3">{{ revokeError }}</v-alert>
        </v-card-text>
        <v-card-actions class="justify-end">
          <v-btn variant="text" :disabled="revoking" @click="target = undefined">取消</v-btn>
          <v-btn variant="flat" color="error" :loading="revoking" @click="revoke">确认撤销</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </v-card>
</template>

<script setup lang="ts">
import { useDialogFocus } from '@/composables/useDialogFocus'
import { onBeforeUnmount, ref, watch } from 'vue'
import { areaTime, chatAreaDetailApi, type EvidenceRecord } from '@/api/chat-area'

const props = defineProps<{ areaId: string }>()
const items = ref<EvidenceRecord[]>([])
const total = ref(0)
const page = ref(1)
const limit = 20
const loading = ref(false)
const error = ref('')
const refreshKey = ref(0)
const draft = ref({ source: '', status: '', from: '', end: '' })
const filters = ref({ ...draft.value })
const sources = [
  { title: '全部来源', value: '' }, { title: '用户', value: 'user' }, { title: 'Agent', value: 'agent' },
  { title: '插件', value: 'plugin' }, { title: '群管理', value: 'groupmgr' }, { title: '历史', value: 'legacy' },
]
const states = [{ title: '全部状态', value: '' }, { title: '可用', value: 'visible' }, { title: '已撤销', value: 'revoked' }]
const headers = [
  { title: '时间', key: 'created_at' }, { title: '角色', key: 'role' }, { title: '来源', key: 'source' },
  { title: '正文摘要', key: 'content', sortable: false }, { title: '派生记忆', key: 'referenced_count' },
  { title: '状态', key: 'forgotten_at' }, { title: '操作', key: 'actions', sortable: false },
]
function sourceText(source: string) { return sources.find(item => item.value === (source || 'legacy'))?.title ?? source }
function apply() {
  if (draft.value.from && draft.value.end && draft.value.from > draft.value.end) { error.value = '开始日期须早于或等于结束日期'; return }
  filters.value = { ...draft.value }
  page.value = 1
  refreshKey.value++
}
watch(() => props.areaId, () => { page.value = 1; items.value = []; detailOpen.value = false; target.value = undefined })
watch([() => props.areaId, page, refreshKey], async ([area, selectedPage], _, cleanup) => {
  let current = true
  cleanup(() => { current = false })
  loading.value = true
  error.value = ''
  try {
    const { source, status, from, end } = filters.value
    const through = end ? new Date(new Date(end + 'T00:00:00+08:00').getTime() + 86400000).toISOString() : undefined
    const { data } = await chatAreaDetailApi.evidence(area, {
      source: source || undefined, status: status || undefined,
      from: from ? from + 'T00:00:00+08:00' : undefined, through, limit, offset: (selectedPage - 1) * limit,
    })
    if (current) { items.value = data.data.list; total.value = data.data.total }
  } catch (failure) { if (current) error.value = failure instanceof Error ? failure.message : '查询失败' }
  finally { if (current) loading.value = false }
}, { immediate: true })

const detailOpen = ref(false)
const detail = ref<EvidenceRecord>()
const detailError = ref('')
const detailLoading = ref(false)
const target = ref<EvidenceRecord>()
const revoking = ref(false)
const revokeError = ref('')
let detailVersion = 0
onBeforeUnmount(() => { detailVersion++ })
watch(target, () => { revokeError.value = '' })
watch(detailOpen, value => { if (!value) detailVersion++ })
watch(() => props.areaId, () => { detailVersion++; detail.value = undefined })
async function show(id: number) {
  const version = ++detailVersion
  detailOpen.value = true
  detail.value = undefined
  detailError.value = ''
  detailLoading.value = true
  try { const { data } = await chatAreaDetailApi.evidenceDetail(props.areaId, id); if (version === detailVersion) detail.value = data.data }
  catch (failure) { if (version === detailVersion) detailError.value = failure instanceof Error ? failure.message : '加载失败' }
  finally { if (version === detailVersion) detailLoading.value = false }
}
async function revoke() {
  if (!target.value || revoking.value) return
  const area = props.areaId
  const id = target.value.id
  revoking.value = true
  revokeError.value = ''
  try {
    await chatAreaDetailApi.forgetEvidence(area, id, '管理面板撤销')
    if (area === props.areaId) {
      if (detail.value?.id === id) { detail.value = undefined; detailOpen.value = false }
      items.value = items.value.map(item => item.id === id ? { ...item, content: '', tool_summary: '', forgotten_at: new Date().toISOString() } : item)
      target.value = undefined
      refreshKey.value++
    }
  } catch (failure) { revokeError.value = failure instanceof Error ? failure.message : '撤销失败' }
  finally { revoking.value = false }
}

useDialogFocus(detailOpen)
useDialogFocus(() => Boolean(target.value))
</script>

<style scoped>
.evidence-table { border: 0; }
.evidence-preview { max-width: 300px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.evidence-content { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
