<template>
  <div>
    <div class="page-header">
      <h1 class="page-title">Prompt 管理</h1>
      <v-btn prepend-icon="mdi-code-json" variant="tonal" :loading="previewLoading" @click="openPreview">编译预览</v-btn>
    </div>
    <v-tabs :model-value="tab" @update:model-value="switchTab" class="settings-tabs mb-3" aria-label="提示词分类">
      <v-tab value="persona">人格提示词</v-tab>
      <v-tab value="other">其他提示词</v-tab>
    </v-tabs>
    <v-tabs v-if="tab === 'persona'" :model-value="personaLayer" @update:model-value="switchLayer" density="compact" class="mb-4" aria-label="人格提示词分类">
      <v-tab value="core">核心人格</v-tab>
      <v-tab value="learned_style">表达风格</v-tab>
      <v-tab value="autobiographical">自传记忆</v-tab>
    </v-tabs>

    <PersonaTable v-if="tab === 'persona' && personaLayer !== 'core'" :key="personaLayer"
      :layer="personaLayer" :title="personaLayer === 'learned_style' ? '表达风格' : '自传记忆'" />
    <v-card v-else variant="outlined" class="settings-card">
      <div class="settings-card-heading">
        <h2>{{ tab === 'persona' ? '核心人格' : '其他提示词' }}</h2>
        <v-btn prepend-icon="mdi-plus" color="primary" variant="flat" size="small" @click="openEditor()">新增</v-btn>
      </div>
      <v-card-text v-if="tab === 'other'" class="pb-0">
        <v-select v-model="typeFilter" :items="typeOptions" label="类型" density="compact" hide-details class="type-filter mb-3" />
      </v-card-text>
      <v-alert v-if="error" type="error" variant="tonal" density="compact" class="ma-4">
        {{ error }} <v-btn variant="text" @click="load">重试</v-btn>
      </v-alert>
      <v-data-table :items="filtered" :headers="headers" :loading="loading" class="scroll-table prompt-table" no-data-text="暂无提示词">
        <template #item.name="{ item }">{{ item.is_system ? '系统行为内核' : item.name }}</template>
        <template #item.content="{ item }"><div class="prompt-content-preview">{{ item.content }}</div></template>
        <template #item.type="{ item }">{{ item.type === 'system' ? item.is_system ? 'System' : 'System（历史）' : item.type === 'custom' ? 'Custom' : '核心人格' }}</template>
        <template #item.is_active="{ item }">
          <v-chip size="small" variant="tonal" :color="item.is_system || item.is_active ? 'success' : 'secondary'">{{ item.is_system ? '系统锁定' : item.is_active ? '生效' : '停用' }}</v-chip>
        </template>
        <template #item.source="{ item }">{{ item.source || '管理员' }}</template>
        <template #item.created_at="{ item }">{{ areaTime(item.created_at) }}</template>
        <template #item.updated_at="{ item }">{{ areaTime(item.updated_at) }}</template>
        <template #item.actions="{ item }">
          <div class="d-flex text-no-wrap">
            <v-btn variant="text" size="small" color="primary" @click="openEditor(item)">查看详情</v-btn>
            <v-btn variant="text" size="small" :disabled="item.is_system" :loading="busy === item.id"
              @click="toggle(item)">{{ item.is_active ? '停用' : '启用' }}</v-btn>
            <v-btn variant="text" size="small" color="error" :disabled="item.is_system" @click="deleting = item">删除</v-btn>
          </div>
        </template>
      </v-data-table>
    </v-card>

    <v-dialog v-model="dialog" max-width="900" :persistent="saving" aria-labelledby="prompt-editor-title">
      <v-card>
        <v-form :disabled="saving" @submit.prevent="save">
          <v-card-title id="prompt-editor-title">{{ draft.id ? '提示词详情' : '新增提示词' }}</v-card-title>
          <v-card-text>
            <v-text-field v-model="draft.name" label="名称" :readonly="draft.is_system" />
            <v-textarea v-model="draft.content" label="内容" :readonly="draft.is_system" rows="13" class="prompt-editor" />
            <v-alert v-if="draft.type === 'system' && !draft.is_system" type="info" variant="tonal" density="compact" class="mb-3">
              历史 System 提示词仍按原顺序生效；保存后转为 Custom。
            </v-alert>
            <v-switch v-if="!draft.is_system" v-model="draft.is_active" label="启用" hide-details />
            <div v-if="draft.id" class="text-caption text-medium-emphasis mt-3">
              来源 {{ draft.source || '管理员' }} · 更新于 {{ areaTime(draft.updated_at) }}
            </div>
            <v-alert v-if="dialogError" type="error" variant="tonal" density="compact" class="mt-3">{{ dialogError }}</v-alert>
          </v-card-text>
          <v-card-actions class="justify-end">
            <v-btn variant="text" :disabled="saving" @click="dialog = false">{{ draft.is_system ? '关闭' : '取消' }}</v-btn>
            <v-btn v-if="!draft.is_system" type="submit" color="primary" variant="flat" :loading="saving">保存</v-btn>
          </v-card-actions>
        </v-form>
      </v-card>
    </v-dialog>

    <v-dialog :model-value="Boolean(deleting)" max-width="430" :persistent="saving" @update:model-value="value => { if (!value) deleting = undefined }">
      <v-card>
        <v-card-title>删除提示词</v-card-title>
        <v-card-text>
          删除「{{ deleting?.name }}」后将不再注入主 Agent。
          <v-alert v-if="deleteError" type="error" variant="tonal" density="compact" class="mt-3">{{ deleteError }}</v-alert>
        </v-card-text>
        <v-card-actions class="justify-end">
          <v-btn variant="text" :disabled="saving" @click="deleting = undefined">取消</v-btn>
          <v-btn color="error" variant="flat" :loading="saving" @click="remove">删除</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>

    <v-dialog v-model="previewOpen" max-width="1000" aria-labelledby="prompt-preview-title">
      <v-card>
        <v-card-title class="d-flex align-center">
          <span id="prompt-preview-title">静态系统指令编译预览</span><v-spacer />
          <v-btn icon="mdi-close" variant="text" aria-label="关闭预览" @click="previewOpen = false" />
        </v-card-title>
        <v-card-text v-if="preview">
          <div class="d-flex flex-wrap ga-2 mb-3">
            <v-chip size="small">版本 {{ preview.version }}</v-chip>
            <v-chip size="small">约 {{ preview.estimated_tokens }} tokens</v-chip>
            <v-chip size="small">{{ preview.runes }} 字符</v-chip>
          </div>
          <v-alert v-for="warning in preview.warnings" :key="warning" type="warning" variant="tonal" density="compact" class="mb-2">{{ warning }}</v-alert>
          <v-textarea :model-value="preview.content" readonly rows="18" class="prompt-editor" />
        </v-card-text>
      </v-card>
    </v-dialog>
  </div>
</template>

<script setup lang="ts">
import { useDialogFocus } from '@/composables/useDialogFocus'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { promptApi, type PromptResp, type PromptPreviewResp } from '@/api'
import { areaTime } from '@/api/chat-area'
import PersonaTable from '@/components/prompt/PersonaTable.vue'

const route = useRoute()
const router = useRouter()
const tab = computed(() => route.query.tab === 'other' ? 'other' : 'persona')
const personaLayer = computed(() => route.query.persona === 'learned_style' || route.query.persona === 'autobiographical' ? route.query.persona : 'core')
const typeFilter = ref('')
const typeOptions = [{ title: '全部', value: '' }, { title: 'System', value: 'system' }, { title: 'Custom', value: 'custom' }]
const items = ref<PromptResp[]>([])
const filtered = computed(() => items.value.filter(item => tab.value === 'persona'
  ? item.type === 'personality'
  : (item.type === 'custom' || item.type === 'system') && (!typeFilter.value || item.type === typeFilter.value)))
const headers = [
  { title: '名称', key: 'name' }, { title: '内容', key: 'content' }, { title: '类型', key: 'type' },
  { title: '状态', key: 'is_active' }, { title: '来源', key: 'source' }, { title: '创建时间', key: 'created_at' },
  { title: '更新时间', key: 'updated_at' }, { title: '操作', key: 'actions', sortable: false },
]
const loading = ref(false)
const error = ref('')
const dialog = ref(false)
const saving = ref(false)
const busy = ref('')
const dialogError = ref('')
const deleteError = ref('')
const deleting = ref<PromptResp>()
const draft = ref<Partial<PromptResp> & { name: string; content: string; type: string; is_active: boolean }>({ name: '', content: '', type: 'personality', is_active: false })
const previewLoading = ref(false)
const previewOpen = ref(false)
const preview = ref<PromptPreviewResp>()

function switchTab(value: unknown) {
  void router.push({ query: { ...route.query, tab: value === 'other' ? 'other' : undefined } })
}
function switchLayer(value: unknown) {
  if (value !== 'core' && value !== 'learned_style' && value !== 'autobiographical') return
  void router.push({ query: { ...route.query, persona: value === 'core' ? undefined : value } })
}

async function load() {
  loading.value = true
  error.value = ''
  try { items.value = (await promptApi.list()).data.data ?? [] }
  catch (failure) { error.value = failure instanceof Error ? failure.message : '加载失败' }
  finally { loading.value = false }
}

function openEditor(item?: PromptResp) {
  dialogError.value = ''
  draft.value = item ? { ...item } : { name: '', content: '', type: tab.value === 'persona' ? 'personality' : 'custom', is_active: false }
  dialog.value = true
}

async function save() {
  if (saving.value || draft.value.is_system) return
  const payload = { name: draft.value.name.trim(), content: draft.value.content.trim(), type: draft.value.type === 'system' ? 'custom' : draft.value.type, is_active: draft.value.is_active }
  if (!payload.name || !payload.content) { dialogError.value = '请输入名称和内容'; return }
  saving.value = true
  dialogError.value = ''
  try {
    if (draft.value.id) await promptApi.update(draft.value.id, payload)
    else await promptApi.create(payload)
    dialog.value = false
    await load()
  } catch (failure) { dialogError.value = failure instanceof Error ? failure.message : '保存失败' }
  finally { saving.value = false }
}
async function toggle(item: PromptResp) {
  if (item.is_system || busy.value) return
  busy.value = item.id
  try { await promptApi.toggle(item.id, !item.is_active); await load() }
  catch (failure) { error.value = failure instanceof Error ? failure.message : '更新失败' }
  finally { busy.value = '' }
}
watch(deleting, () => { deleteError.value = '' })
async function remove() {
  if (!deleting.value || deleting.value.is_system || saving.value) return
  saving.value = true
  try { await promptApi.delete(deleting.value.id); deleting.value = undefined; await load() }
  catch (failure) { deleteError.value = failure instanceof Error ? failure.message : '删除失败' }
  finally { saving.value = false }
}
async function openPreview() {
  if (previewLoading.value) return
  previewLoading.value = true
  try { preview.value = (await promptApi.preview()).data.data; previewOpen.value = true }
  catch (failure) { error.value = failure instanceof Error ? failure.message : '编译失败' }
  finally { previewLoading.value = false }
}

onMounted(load)

useDialogFocus(dialog)
useDialogFocus(previewOpen)
useDialogFocus(() => Boolean(deleting.value))
</script>

<style scoped>
.prompt-table { border: 0; }
.prompt-content-preview {
  max-width: 280px;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
  overflow-wrap: anywhere;
}
.prompt-editor :deep(textarea) { font-family: 'Space Mono', monospace; font-size: 0.875rem; }
.type-filter { max-width: 200px; }
</style>
