<template>
  <div>
    <div class="page-header">
      <v-btn variant="text" prepend-icon="mdi-arrow-left" :to="{ name: 'ChatAreas' }">聊天区域</v-btn>
      <h1 class="page-title">{{ title }}</h1>
      <div class="page-subtitle">{{ areaId }}</div>
    </div>

    <v-alert v-if="loadError" type="error" variant="tonal" class="mb-4">{{ loadError }}</v-alert>
    <v-tabs :model-value="tab" @update:model-value="switchTab" color="primary" class="mb-4" show-arrows>
      <v-tab value="session">会话概览</v-tab>
      <v-tab value="audit">交互审计</v-tab>
      <v-tab value="memory">Agent 记忆</v-tab>
      <v-tab value="words">词云</v-tab>
    </v-tabs>

    <template v-if="snapshot">
      <SessionOverview v-if="tab === 'session'" :key="areaId" :snapshot="snapshot" @refresh="snapshot = $event" />
      <InteractionAudit v-else-if="tab === 'audit'" :key="areaId" :area-id="areaId" />
      <MemoryV2Page v-else-if="tab === 'memory'" :key="areaId" :area-id="areaId" />
      <AreaWordCloud v-else :key="areaId" :area-id="areaId" />
    </template>
    <v-progress-linear v-else-if="!loadError" indeterminate />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatAreaDetailApi, type SessionSnapshot } from '@/api/chat-area'

const SessionOverview = defineAsyncComponent(() => import('@/components/chat-area/SessionOverview.vue'))
const InteractionAudit = defineAsyncComponent(() => import('@/components/chat-area/InteractionAudit.vue'))
const MemoryV2Page = defineAsyncComponent(() => import('@/views/MemoryV2Page.vue'))
const AreaWordCloud = defineAsyncComponent(() => import('@/components/chat-area/AreaWordCloud.vue'))

const route = useRoute()
const router = useRouter()
const areaId = computed(() => String(route.params.id))
const tabs = ['session', 'audit', 'memory', 'words']
const tab = computed(() => tabs.find(value => value === route.query.tab) ?? 'session')
const snapshot = ref<SessionSnapshot>()
const loadError = ref('')
const title = computed(() => {
  const current = snapshot.value
  if (!current) return '聊天区域详情'
  const name = current.metadata.group_name || current.metadata.nickname
  const type = current.area_type === 'group' ? '群聊' : '私聊'
  return name ? `${String(name)} · ${type} ${current.target_id}` : `${type} ${current.target_id}`
})

function switchTab(value: unknown) {
  void router.replace({ query: { ...route.query, tab: value === 'session' ? undefined : String(value) } })
}

watch(areaId, async (id, _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  snapshot.value = undefined
  loadError.value = ''
  try {
    const result = await chatAreaDetailApi.session(id)
    if (current) snapshot.value = result.data.data
  } catch (error) {
    if (current) loadError.value = error instanceof Error ? error.message : '加载聊天区域失败'
  }
}, { immediate: true })
</script>
