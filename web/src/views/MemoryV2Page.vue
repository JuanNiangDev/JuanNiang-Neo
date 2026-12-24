<template>
  <div>
    <div v-if="!areaId" class="page-header">
      <div class="page-title">Agent Memory V2</div>
      <div class="page-subtitle">按 ChatArea 管理原子记忆、策略、人格与 RAG outbox</div>
    </div>

    <v-card v-if="!areaId" rounded="lg" elevation="1" class="pa-4 mb-4">
      <v-row dense align="center">
        <v-col cols="12" md="8">
          <v-select v-model="chatAreaId" :items="chatAreaItems" item-title="label" item-value="value" label="ChatArea" density="compact" hide-details />
        </v-col>
        <v-col cols="12" md="4"><v-btn block color="primary" :loading="loading" @click="refresh">加载</v-btn></v-col>
      </v-row>
      <v-alert type="info" variant="tonal" density="compact" class="mt-3">
        ChatArea 之间严格隔离；这里只管理当前聊天事实。跨聊天人格请使用下方“核心人格 / 表达风格”。
      </v-alert>
      <div v-if="migrationStatus" class="text-caption text-medium-emphasis mt-2">
        迁移：legacy summaries={{ migrationStatus.imported_legacy_summaries }}，style candidates={{ migrationStatus.imported_style_candidates }}；
        队列：formation={{ migrationStatus.pending_formation }}/{{ migrationStatus.running_formation }}，outbox={{ migrationStatus.pending_outbox }}/{{ migrationStatus.running_outbox }}
      </div>
    </v-card>

    <v-progress-linear v-if="areaId && loading" indeterminate class="mb-3" />
    <v-card v-if="chatAreaId" rounded="lg" elevation="1" class="mb-4">
      <v-card-title>ChatArea 策略</v-card-title>
      <v-card-text>
        <v-row dense>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.working_ttl_seconds" label="工作 TTL（秒）" type="number" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.working_window" label="窗口消息数" type="number" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.formation_threshold" label="新消息压缩阈值" type="number" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.idle_formation_seconds" label="低于阈值等待（秒）" type="number" /></v-col>
          <v-col cols="6" md="2"><v-select v-model="policy.plugin_output" label="插件输出" :items="['working', 'none']" /></v-col>
          <v-col cols="6" md="2"><v-select v-model="policy.plugin_long_term" label="插件长期" :items="['explicit', 'extract']" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.short_decay_days" label="短期衰减（天）" type="number" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.long_decay_days" label="长期衰减（天）" type="number" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.protection_line" label="保护线" type="number" step="0.05" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.dormant_threshold" label="残片阈值" type="number" step="0.01" /></v-col>
          <v-col cols="6" md="2"><v-text-field v-model.number="policy.dormant_grace_days" label="残片宽限（天）" type="number" /></v-col>
        </v-row>
        <div class="d-flex flex-wrap ga-2">
          <v-switch v-model="policy.enabled" label="启用 Memory V2" color="primary" hide-details />
          <v-spacer />
          <v-btn variant="tonal" color="primary" @click="savePolicy">保存策略</v-btn>
          <v-btn variant="tonal" @click="rebuildNamespace">重建 namespace</v-btn>
          <v-btn variant="tonal" color="error" @click="forgetArea">遗忘 ChatArea</v-btn>
        </div>
      </v-card-text>
    </v-card>

    <v-card rounded="lg" elevation="1" class="mb-4">
      <v-card-title class="d-flex align-center">记忆条目<v-spacer /><v-btn size="small" variant="tonal" @click="showAdd = !showAdd">手工新增</v-btn></v-card-title>
      <v-card-text>
        <v-row dense>
          <v-col cols="6" md="2"><v-select v-model="filters.kind" clearable label="kind" :items="[...kinds, 'response_strategy']" /></v-col>
          <v-col cols="6" md="2"><v-select v-model="filters.status" clearable label="status" :items="statuses" /></v-col>
          <v-col cols="6" md="3"><v-text-field v-model="filters.ppid" label="插件 PPID" /></v-col>
          <v-col cols="6" md="3"><v-text-field v-model="filters.execution_id" label="execution ID" /></v-col>
          <v-col cols="12" md="2"><v-btn block variant="tonal" @click="loadItems">筛选</v-btn></v-col>
        </v-row>
        <v-row v-if="showAdd" dense class="mb-3">
          <v-col cols="12" md="2"><v-select v-model="draft.kind" label="kind" :items="kinds" /></v-col>
          <v-col cols="12" md="2"><v-select v-model="draft.layer" label="layer" :items="['short', 'long']" /></v-col>
          <v-col cols="12" md="2"><v-text-field v-model.number="draft.subject_user_id" clearable label="成员 QQ（可选）" type="number" /></v-col>
          <v-col cols="12" md="2"><v-text-field v-model="draft.fact_key" label="fact_key" /></v-col>
          <v-col cols="12" md="3"><v-text-field v-model="draft.content" label="内容（最多 500 字）" /></v-col>
          <v-col cols="12" md="2"><v-btn block color="primary" @click="addItem">新增</v-btn></v-col>
        </v-row>
        <v-row v-if="!areaId" dense class="mb-3">
          <v-col cols="12" md="3"><v-text-field v-model.number="evidenceRecordId" clearable label="ChatRecord 证据 ID" type="number" hide-details /></v-col>
          <v-col cols="12" md="7"><v-text-field v-model="evidenceForgetReason" label="遗忘原因（审计）" hide-details /></v-col>
          <v-col cols="12" md="2"><v-btn block variant="tonal" color="warning" :disabled="!evidenceRecordId" @click="forgetEvidence">撤销原文证据</v-btn></v-col>
        </v-row>
        <v-table density="compact">
          <thead><tr><th>kind / 层 / 状态</th><th>成员</th><th>内容</th><th>强度</th><th>来源</th><th>版本</th><th></th></tr></thead>
          <tbody>
            <tr v-for="item in items" :key="item.id">
              <td><v-chip size="x-small">{{ item.kind }}</v-chip> <v-chip size="x-small">{{ item.layer }}</v-chip> <v-chip size="x-small" :color="item.status === 'active' ? 'success' : item.status === 'dormant' ? 'warning' : undefined">{{ item.status }}</v-chip></td>
              <td class="text-caption">{{ item.subject_user_id || '群级' }}</td>
              <td style="max-width: 520px">{{ item.content }}</td>
              <td class="text-caption">{{ item.effective_strength.toFixed(2) }}<br />{{ item.pinned_at ? 'pinned' : `×${item.reinforcement_count}` }}</td>
              <td class="text-caption">{{ item.plugin_ppid || 'agent/admin' }}<br />{{ item.plugin_execution_id || '' }}</td>
              <td>v{{ item.version }}</td>
              <td class="text-no-wrap">
                <v-btn v-if="item.status === 'active' || item.status === 'dormant'" :icon="item.pinned_at ? 'mdi-pin-off' : 'mdi-pin'" size="x-small" variant="text" @click="togglePin(item)" />
                <v-btn v-if="item.kind !== 'response_strategy' && (item.status === 'active' || item.status === 'dormant')" icon="mdi-pencil" size="x-small" variant="text" @click="correctItem(item)" />
                <v-btn v-if="item.status === 'active'" icon="mdi-cancel" size="x-small" variant="text" color="error" @click="disableItem(item.id)" />
              </td>
            </tr>
          </tbody>
        </v-table>
        <div v-if="!items.length" class="text-medium-emphasis text-center py-6">当前筛选下没有记忆</div>
      </v-card-text>
    </v-card>

    <v-card v-if="!areaId" rounded="lg" elevation="1" class="mb-4">
      <v-card-title>单插件记忆策略</v-card-title>
      <v-card-text>
        <v-row dense>
          <v-col cols="12" md="6"><v-text-field v-model="pluginPolicyDraft.plugin_ppid" label="插件 PPID" /></v-col>
          <v-col cols="6" md="2"><v-select v-model="pluginPolicyDraft.output" label="输出" :items="['working', 'none']" /></v-col>
          <v-col cols="6" md="2"><v-select v-model="pluginPolicyDraft.long_term" label="长期" :items="['explicit', 'extract']" /></v-col>
          <v-col cols="12" md="2"><v-btn block color="primary" @click="savePluginPolicy(pluginPolicyDraft)">保存覆盖</v-btn></v-col>
        </v-row>
        <v-table v-if="pluginPolicies.length" density="compact">
          <thead><tr><th>PPID</th><th>输出</th><th>长期</th><th></th></tr></thead>
          <tbody>
            <tr v-for="item in pluginPolicies" :key="item.plugin_ppid">
              <td>{{ item.plugin_ppid }}</td>
              <td><v-select v-model="item.output" :items="['working', 'none']" density="compact" hide-details /></td>
              <td><v-select v-model="item.long_term" :items="['explicit', 'extract']" density="compact" hide-details /></td>
              <td><v-btn size="small" variant="tonal" @click="savePluginPolicy(item)">保存</v-btn></td>
            </tr>
          </tbody>
        </v-table>
        <div v-else class="text-medium-emphasis text-center py-4">没有单插件覆盖，使用 manifest 与 ChatArea 策略</div>
      </v-card-text>
    </v-card>

    <v-card v-if="!areaId" rounded="lg" elevation="1" class="mb-4">
      <v-card-title>近期插件执行</v-card-title>
      <v-card-text>
        <v-table density="compact">
          <thead><tr><th>插件 / 入口</th><th>状态</th><th>execution ID</th><th>时间</th></tr></thead>
          <tbody>
            <tr v-for="item in pluginExecutions" :key="item.id">
              <td>{{ item.plugin_name }}<br /><span class="text-caption">{{ item.entry }}</span></td>
              <td>{{ item.status }}</td>
              <td class="text-caption">{{ item.id }}</td>
              <td>{{ item.started_at }}</td>
            </tr>
          </tbody>
        </v-table>
        <div v-if="!pluginExecutions.length" class="text-medium-emphasis text-center py-4">当前 ChatArea 没有插件执行记录</div>
      </v-card-text>
    </v-card>

    <v-row v-if="!areaId">
      <v-col cols="12" md="7">
        <v-card rounded="lg" elevation="1">
          <v-card-title>核心人格 / 表达风格</v-card-title>
          <v-card-text>
            <v-row dense>
              <v-col cols="12" md="3"><v-select v-model="personaDraft.layer" :items="['core', 'learned_style', 'autobiographical']" label="层" /></v-col>
              <v-col cols="12" md="7"><v-text-field v-model="personaDraft.content" label="人格或抽象表达风格" /></v-col>
              <v-col cols="12" md="2"><v-btn block color="primary" @click="savePersona">新增</v-btn></v-col>
            </v-row>
            <v-list density="compact"><v-list-item v-for="p in persona" :key="p.id" :title="p.content" :subtitle="`${p.layer} · ${p.status}`" /></v-list>
          </v-card-text>
        </v-card>
      </v-col>
      <v-col cols="12" md="5">
        <v-card rounded="lg" elevation="1">
          <v-card-title>索引 Outbox</v-card-title>
          <v-card-text>
            <v-list density="compact">
              <v-list-item v-for="job in outbox" :key="job.id" :title="`${job.operation} · ${job.status}`" :subtitle="`${job.namespace} · attempts=${job.attempts}`">
                <template #append><v-btn v-if="job.status !== 'running'" size="x-small" variant="text" @click="retryOutbox(job.id)">重试</v-btn></template>
              </v-list-item>
            </v-list>
          </v-card-text>
        </v-card>
      </v-col>
    </v-row>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { chatAreaApi, memoryV2Api, type ChatAreaResp, type MemoryV2Item, type MemoryV2Policy, type PersonaV2Item, type PluginMemoryV2Policy } from '@/api'
import { useToastStore } from '@/stores/toast'

const props = defineProps<{ areaId?: string }>()
const toast = useToastStore()
const loading = ref(false)
const chatAreaId = ref(props.areaId || '')
const chatAreaItems = ref<{label: string; value: string}[]>([])
const items = ref<MemoryV2Item[]>([])
const persona = ref<PersonaV2Item[]>([])
const outbox = ref<any[]>([])
const pluginPolicies = ref<PluginMemoryV2Policy[]>([])
const pluginExecutions = ref<any[]>([])
const migrationStatus = ref<any>(null)
const showAdd = ref(false)
const evidenceRecordId = ref<number | null>(null)
const evidenceForgetReason = ref('用户要求忘记原话')
const kinds = ['fact', 'profile', 'episode', 'relationship', 'state', 'group_culture', 'legacy_summary']
const statuses = ['candidate', 'active', 'superseded', 'disabled', 'dormant', 'expired']
const filters = ref({ kind: '', status: '', ppid: '', execution_id: '' })
const draft = ref<{kind: string; layer: 'short' | 'long'; subject_user_id: number | null; fact_key: string; content: string}>({ kind: 'fact', layer: 'long', subject_user_id: null, fact_key: '', content: '' })
const personaDraft = ref<PersonaV2Item>({ layer: 'core', content: '', status: 'active', confidence: 1, source: 'admin' })
const pluginPolicyDraft = ref<PluginMemoryV2Policy>({ plugin_ppid: '', output: 'working', long_term: 'explicit' })
const policy = ref<MemoryV2Policy>({ working_ttl_seconds: 604800, working_window: 100, formation_threshold: 20, idle_formation_seconds: 120, short_decay_days: 30, long_decay_days: 200, protection_line: .5, dormant_threshold: .1, dormant_grace_days: 30, plugin_output: 'working', plugin_long_term: 'explicit', enabled: true })

async function loadAreas() {
  const list = (await chatAreaApi.list()).data.data || []
  chatAreaItems.value = list.map((a: ChatAreaResp) => ({ label: `${a.area_type === 'private' ? '私聊' : '群聊'} ${a.target_id} (${a.id.slice(0, 8)})`, value: a.id }))
  if (!chatAreaId.value && chatAreaItems.value.length) chatAreaId.value = chatAreaItems.value[0].value
}
async function loadItems() {
  if (!chatAreaId.value) return
  const res = await memoryV2Api.list({ chat_area_id: chatAreaId.value, ...filters.value })
  items.value = res.data.data?.list || []
}
async function refresh() {
  if (!chatAreaId.value) return
  loading.value = true
  try {
    if (props.areaId) {
      const [response] = await Promise.all([memoryV2Api.getPolicy(chatAreaId.value), loadItems()])
      policy.value = response.data.data
      return
    }
    const [p, ps, ob, pp, pe, ms] = await Promise.all([memoryV2Api.getPolicy(chatAreaId.value), memoryV2Api.listPersona(), memoryV2Api.outbox({ limit: 30 }), memoryV2Api.listPluginPolicies(), memoryV2Api.pluginExecutions({ chat_area_id: chatAreaId.value, limit: 20 }), memoryV2Api.status()])
    policy.value = p.data.data
    persona.value = ps.data.data || []
    outbox.value = ob.data.data || []
    pluginPolicies.value = pp.data.data || []
    pluginExecutions.value = pe.data.data?.list || []
    migrationStatus.value = ms.data.data || null
    await loadItems()
  } catch (e: any) { toast.error(e?.message || '加载失败') } finally { loading.value = false }
}
async function savePolicy() { try { await memoryV2Api.savePolicy(chatAreaId.value, policy.value); toast.success('策略已保存') } catch { toast.error('策略保存失败') } }
async function addItem() { try { await memoryV2Api.add({ scope: 'chat_area', chat_area_id: chatAreaId.value, kind: draft.value.kind, layer: draft.value.layer, subject_user_id: draft.value.subject_user_id || undefined, fact_key: draft.value.fact_key, content: draft.value.content, confidence: 1, importance: .5 }); draft.value.content = ''; await loadItems() } catch { toast.error('新增失败') } }
async function disableItem(id: string) { try { await memoryV2Api.disable(id); await loadItems() } catch { toast.error('禁用失败') } }
async function togglePin(item: MemoryV2Item) { try { await memoryV2Api.pin(item.id, !item.pinned_at); await loadItems() } catch { toast.error('更新 pin 失败') } }
async function correctItem(item: MemoryV2Item) { const content = window.prompt('输入纠正后的内容；旧版本会保留为 superseded', item.content); if (!content || content.trim() === item.content.trim()) return; try { await memoryV2Api.correct(item.id, content.trim()); toast.success('已生成纠正版本'); await loadItems() } catch { toast.error('纠正失败') } }
async function forgetEvidence() { if (!evidenceRecordId.value || !confirm('这会清空原文并级联撤销仅由该原文支持的派生记忆，确认继续？')) return; try { await memoryV2Api.forgetEvidence(evidenceRecordId.value, evidenceForgetReason.value); toast.success('原文证据已撤销'); evidenceRecordId.value = null; await loadItems() } catch { toast.error('撤销证据失败') } }
async function savePersona() { try { await memoryV2Api.savePersona(personaDraft.value); personaDraft.value.content = ''; await refresh() } catch { toast.error('人格保存失败') } }
async function savePluginPolicy(item: PluginMemoryV2Policy) { if (!item.plugin_ppid.trim()) { toast.error('请输入插件 PPID'); return }; try { await memoryV2Api.savePluginPolicy(item.plugin_ppid.trim(), item); pluginPolicyDraft.value = { plugin_ppid: '', output: 'working', long_term: 'explicit' }; toast.success('插件策略已保存'); await refresh() } catch { toast.error('插件策略保存失败') } }
async function retryOutbox(id: string) { try { await memoryV2Api.retryOutbox(id); toast.success('Outbox 已重新排队'); await refresh() } catch { toast.error('Outbox 重试失败') } }
async function rebuildNamespace() { try { await memoryV2Api.rebuild(chatAreaId.value); toast.success('已加入重建队列'); await refresh() } catch { toast.error('重建失败') } }
async function forgetArea() { if (!confirm('确认遗忘当前 ChatArea 的工作记忆和长期记忆？')) return; try { await memoryV2Api.forget(chatAreaId.value); toast.success('已遗忘'); await refresh() } catch { toast.error('遗忘失败') } }

onMounted(async () => { try { if (!props.areaId) await loadAreas(); await refresh() } catch { toast.error('初始化失败') } })
</script>
