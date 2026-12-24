<template>
  <v-card variant="outlined" class="settings-card">
    <div class="settings-card-heading">
      <h2>插件记忆策略</h2>
      <v-btn size="small" variant="text" prepend-icon="mdi-refresh" :loading="loading" @click="load">刷新</v-btn>
    </div>
    <v-alert v-if="error" type="error" variant="tonal" density="compact" class="ma-4">{{ error }}</v-alert>
    <v-data-table :headers="headers" :items="items" :loading="loading" class="scroll-table policy-table" no-data-text="暂无插件策略">
      <template #item.name="{ item }">
        <div class="py-2">{{ item.name }} <span class="text-caption text-medium-emphasis">{{ item.version }}</span></div>
        <p class="text-caption text-medium-emphasis plugin-description pb-2">{{ item.description }}</p>
      </template>
      <template #item.is_active="{ item }"><v-chip size="small" variant="tonal" :color="item.installed && item.is_active ? 'success' : 'secondary'">
        {{ !item.installed ? '已卸载' : item.is_active ? '运行中' : '已停用' }}
      </v-chip></template>
      <template #item.current="{ item }">{{ outputText(item.current.output) }}<br /><span class="text-caption">{{ longText(item.current.long_term) }}</span></template>
      <template #item.policy_source="{ item }">{{ item.policy_source === 'override' ? '管理员策略' : '插件默认' }}</template>
      <template #item.actions="{ item }"><v-btn size="small" color="primary" variant="text" @click="open(item)">编辑</v-btn></template>
    </v-data-table>
    <v-dialog :model-value="Boolean(editing)" max-width="520" :persistent="saving" @update:model-value="value => { if (!value) editing = undefined }">
      <v-card>
        <v-form :disabled="saving" @submit.prevent="save">
          <v-card-title>编辑插件记忆策略</v-card-title>
          <v-card-text>
            <div class="text-subtitle-1 mb-1">{{ editing?.name }}</div>
            <div class="text-caption text-medium-emphasis text-break mb-4">{{ editing?.plugin_ppid }}</div>
            <v-select v-model="draft.output" label="工作记忆" :items="outputOptions" />
            <v-select v-model="draft.long_term" label="长期记忆" :items="longOptions" />
            <p class="text-caption text-medium-emphasis">
              插件默认 {{ outputText(editing?.manifest.output || 'working') }}，{{ longText(editing?.manifest.long_term || 'explicit') }}。
              区域策略和单次发送设置仍会限制接收范围。
            </p>
            <v-alert v-if="saveError" type="error" variant="tonal" density="compact" class="mt-3">{{ saveError }}</v-alert>
          </v-card-text>
          <v-card-actions class="justify-end">
            <v-btn variant="text" :disabled="saving" @click="editing = undefined">取消</v-btn>
            <v-btn type="submit" color="primary" variant="flat" :loading="saving">保存</v-btn>
          </v-card-actions>
        </v-form>
      </v-card>
    </v-dialog>
  </v-card>
</template>

<script setup lang="ts">
import { useDialogFocus } from '@/composables/useDialogFocus'
import { onMounted, ref } from 'vue'
import { memoryV2Api, type PluginMemoryCatalogItem, type PluginMemoryV2Policy } from '@/api'

const items = ref<PluginMemoryCatalogItem[]>([])
const loading = ref(false)
const error = ref('')
const editing = ref<PluginMemoryCatalogItem>()
const saving = ref(false)
const saveError = ref('')
const draft = ref<PluginMemoryV2Policy>({ plugin_ppid: '', output: 'working', long_term: 'explicit' })
const outputOptions = [{ title: '写入工作记忆', value: 'working' }, { title: '不记录', value: 'none' }]
const longOptions = [{ title: '插件显式提交', value: 'explicit' }, { title: '允许提取', value: 'extract' }]
const headers = [
  { title: '插件', key: 'name' }, { title: 'PPID', key: 'plugin_ppid' }, { title: '插件状态', key: 'is_active' },
  { title: '当前策略', key: 'current', sortable: false }, { title: '策略来源', key: 'policy_source' },
  { title: '操作', key: 'actions', sortable: false },
]

function outputText(value: string) { return value === 'none' ? '不记录' : '写入工作记忆' }
function longText(value: string) { return value === 'extract' ? '允许长期提取' : '仅显式提交长期记忆' }
async function load() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try { items.value = (await memoryV2Api.pluginCatalog()).data.data ?? [] }
  catch (failure) { error.value = failure instanceof Error ? failure.message : '加载失败' }
  finally { loading.value = false }
}
function open(item: PluginMemoryCatalogItem) {
  editing.value = item
  saveError.value = ''
  draft.value = {
    plugin_ppid: item.plugin_ppid,
    output: (item.override?.output ?? item.manifest.output) === 'none' ? 'none' : 'working',
    long_term: (item.override?.long_term ?? item.manifest.long_term) === 'extract' ? 'extract' : 'explicit',
  }
}
async function save() {
  if (saving.value || !editing.value) return
  saving.value = true
  saveError.value = ''
  try { await memoryV2Api.savePluginPolicy(draft.value.plugin_ppid, { ...draft.value }); editing.value = undefined; await load() }
  catch (failure) { saveError.value = failure instanceof Error ? failure.message : '保存失败' }
  finally { saving.value = false }
}
onMounted(load)

useDialogFocus(() => Boolean(editing.value))
</script>

<style scoped>
.policy-table { border: 0; }
.plugin-description { min-width: 180px; max-width: 320px; white-space: normal; }
</style>
