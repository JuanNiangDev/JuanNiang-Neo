<template>
  <v-card variant="outlined" class="settings-card">
    <div class="settings-card-heading">
      <h2>{{ title }}</h2>
      <v-btn color="primary" variant="flat" size="small" prepend-icon="mdi-plus" @click="open()">新增</v-btn>
    </div>
    <v-alert v-if="error" type="error" variant="tonal" density="compact" class="ma-4">
      {{ error }} <v-btn variant="text" @click="load">重试</v-btn>
    </v-alert>
    <v-data-table class="scroll-table persona-table" :items="items" :headers="headers" :loading="loading" no-data-text="暂无条目">
      <template #item.content="{ item }"><div class="persona-preview">{{ item.content }}</div></template>
      <template #item.status="{ item }">
        <v-chip size="small" variant="tonal" :color="item.status === 'active' ? 'success' : item.status === 'candidate' ? 'warning' : 'secondary'">
          {{ statusText(item.status) }}
        </v-chip>
      </template>
      <template #item.confidence="{ item }">{{ Math.round(item.confidence * 100) }}%</template>
      <template #item.source="{ item }">{{ item.source || '管理员' }}</template>
      <template #item.created_at="{ item }">{{ areaTime(item.created_at) }}</template>
      <template #item.updated_at="{ item }">{{ areaTime(item.updated_at) }}</template>
      <template #item.actions="{ item }">
        <div class="d-flex ga-1 text-no-wrap">
          <v-btn size="small" variant="text" color="primary" @click="open(item)">查看详情</v-btn>
          <v-btn size="small" variant="text" :loading="busy === item.id" @click="toggle(item)">{{ item.status === 'active' ? '停用' : '启用' }}</v-btn>
          <v-btn size="small" variant="text" color="error" @click="deleting = item">删除</v-btn>
        </div>
      </template>
    </v-data-table>
    <v-dialog v-model="dialog" max-width="680" :persistent="saving" aria-labelledby="persona-editor-title">
      <v-card>
        <v-form :disabled="saving || detailLoading" @submit.prevent="save">
          <v-card-title id="persona-editor-title">{{ draft.id ? title + '详情' : '新增' + title }}</v-card-title>
          <v-card-text>
            <v-progress-linear v-if="detailLoading" indeterminate class="mb-3" />
            <v-textarea v-model="draft.content" label="内容" rows="6" :counter="2000" />
            <div class="settings-fields">
              <v-select v-model="draft.status" label="状态" :items="states" />
              <v-text-field v-model.number="draft.confidence" label="置信度" type="number" min="0" max="1" step="0.01" />
            </div>
            <dl v-if="draft.id" class="settings-details text-body-2">
              <div><dt>来源</dt><dd>{{ draft.source || '管理员' }}</dd></div>
              <div><dt>创建时间</dt><dd>{{ areaTime(draft.created_at) }}</dd></div>
              <div><dt>更新时间</dt><dd>{{ areaTime(draft.updated_at) }}</dd></div>
            </dl>
            <v-alert v-if="dialogError" type="error" variant="tonal" density="compact" class="mt-3">{{ dialogError }}</v-alert>
          </v-card-text>
          <v-card-actions class="justify-end">
            <v-btn variant="text" :disabled="saving" @click="dialog = false">取消</v-btn>
            <v-btn type="submit" color="primary" variant="flat" :disabled="detailLoading" :loading="saving">保存</v-btn>
          </v-card-actions>
        </v-form>
      </v-card>
    </v-dialog>
    <v-dialog :model-value="Boolean(deleting)" max-width="430" :persistent="saving" @update:model-value="value => { if (!value) deleting = undefined }">
      <v-card>
        <v-card-title>删除{{ title }}</v-card-title>
        <v-card-text>
          <p class="persona-preview mb-3">{{ deleting?.content }}</p>
          <p>删除后将不再参与主 Agent 上下文。</p>
          <v-alert v-if="deleteError" type="error" variant="tonal" density="compact" class="mt-3">{{ deleteError }}</v-alert>
        </v-card-text>
        <v-card-actions class="justify-end">
          <v-btn variant="text" :disabled="saving" @click="deleting = undefined">取消</v-btn>
          <v-btn color="error" variant="flat" :loading="saving" @click="remove">删除</v-btn>
        </v-card-actions>
      </v-card>
    </v-dialog>
  </v-card>
</template>

<script setup lang="ts">
import { useDialogFocus } from '@/composables/useDialogFocus'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { memoryV2Api, type PersonaV2Item } from '@/api'
import { areaTime } from '@/api/chat-area'

const props = defineProps<{ layer: PersonaV2Item['layer']; title: string }>()
const items = ref<PersonaV2Item[]>([])
const loading = ref(false)
const error = ref('')
const dialog = ref(false)
const saving = ref(false)
const busy = ref('')
const dialogError = ref('')
const deleteError = ref('')
const deleting = ref<PersonaV2Item>()
const emptyDraft = (): PersonaV2Item => ({ layer: props.layer, content: '', status: 'candidate', confidence: 1 })
const draft = ref(emptyDraft())
const states = [{ title: '候选', value: 'candidate' }, { title: '生效', value: 'active' }, { title: '停用', value: 'disabled' }]
const headers = computed(() => [
  { title: '内容', key: 'content' }, { title: '状态', key: 'status' }, { title: '置信度', key: 'confidence' },
  { title: '来源', key: 'source' }, { title: '创建时间', key: 'created_at' }, { title: '更新时间', key: 'updated_at' },
  { title: '操作', key: 'actions', sortable: false },
])

function statusText(value: string) { return states.find(item => item.value === value)?.title ?? value }
async function load() {
  loading.value = true
  error.value = ''
  try {
    const { data } = await memoryV2Api.listPersona()
    items.value = (data.data ?? []).filter((item: PersonaV2Item) => item.layer === props.layer)
  } catch (failure) { error.value = failure instanceof Error ? failure.message : '加载失败' }
  finally { loading.value = false }
}

let detailRequest = 0
const detailLoading = ref(false)
watch(dialog, value => { if (!value) { detailRequest++; detailLoading.value = false } })
onBeforeUnmount(() => { detailRequest++ })
async function open(item?: PersonaV2Item) {
  const request = ++detailRequest
  dialogError.value = ''
  draft.value = item ? { ...item } : emptyDraft()
  dialog.value = true
  detailLoading.value = Boolean(item?.id)
  if (item?.id) {
    try { const result = await memoryV2Api.getPersona(item.id); if (request === detailRequest) draft.value = result.data.data }
    catch (failure) { if (request === detailRequest) dialogError.value = failure instanceof Error ? failure.message : '加载详情失败' }
    finally { if (request === detailRequest) detailLoading.value = false }
  }
}

async function save() {
  if (saving.value || detailLoading.value) return
  dialogError.value = ''
  const content = draft.value.content.trim()
  if (!content || Array.from(content).length > 2000 || draft.value.confidence < 0 || draft.value.confidence > 1) {
    dialogError.value = '请输入 1–2000 字内容，置信度范围为 0–1'
    return
  }
  saving.value = true
  try {
    const payload = { ...draft.value, content }
    if (draft.value.id) await memoryV2Api.updatePersona(draft.value.id, payload)
    else await memoryV2Api.savePersona(payload)
    dialog.value = false
    await load()
  } catch (failure) { dialogError.value = failure instanceof Error ? failure.message : '保存失败' }
  finally { saving.value = false }
}

async function toggle(item: PersonaV2Item) {
  if (!item.id || busy.value) return
  busy.value = item.id
  error.value = ''
  try { await memoryV2Api.togglePersona(item.id, item.status !== 'active'); await load() }
  catch (failure) { error.value = failure instanceof Error ? failure.message : '更新失败' }
  finally { busy.value = '' }
}

watch(deleting, () => { deleteError.value = '' })
async function remove() {
  if (!deleting.value?.id || saving.value) return
  saving.value = true
  try { await memoryV2Api.deletePersona(deleting.value.id); deleting.value = undefined; await load() }
  catch (failure) { deleteError.value = failure instanceof Error ? failure.message : '删除失败' }
  finally { saving.value = false }
}

onMounted(load)

useDialogFocus(dialog)
useDialogFocus(() => Boolean(deleting.value))
</script>

<style scoped>
.persona-preview { max-width: 360px; white-space: pre-wrap; overflow-wrap: anywhere; }
.persona-table { border: 0; }
</style>
