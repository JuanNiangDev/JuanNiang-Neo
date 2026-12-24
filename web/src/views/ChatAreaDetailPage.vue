<template>
  <div>
    <v-btn variant="text" prepend-icon="mdi-arrow-left" :to="listRoute" class="mb-3">聊天区域</v-btn>
    <div class="page-header">
      <h1 class="page-title">{{ title }}</h1>
      <div v-if="snapshot" class="d-flex flex-wrap align-center ga-2">
        <v-chip size="small" variant="tonal" color="primary">{{ snapshot.area_type === 'group' ? '群聊' : '私聊' }}</v-chip>
        <span v-if="areaName" class="text-body-2 text-medium-emphasis">{{ snapshot.target_id }}</span>
      </div>
    </div>

    <v-tabs :model-value="tab" @update:model-value="switchTab" color="primary" class="mb-4 area-tabs" aria-label="聊天区域详情">
      <v-tab value="session">会话概览</v-tab>
      <v-tab value="audit">交互审计</v-tab>
      <v-tab value="memory">Agent 记忆</v-tab>
      <v-tab value="words">词云</v-tab>
    </v-tabs>

    <SessionOverview v-if="tab === 'session'" :key="areaId" :area-id="areaId" :snapshot="snapshot"
      :session-loading="sessionLoading" :session-error="sessionError" @refresh="snapshot = $event" @retry="sessionRetry++" />
    <InteractionAudit v-else-if="tab === 'audit'" :key="areaId" :area-id="areaId" />
    <MemoryV2Page v-else-if="tab === 'memory'" :key="areaId" :area-id="areaId" />
    <AreaWordCloud v-else :key="areaId" :area-id="areaId" />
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
const listRoute = computed(() => ({
  name: 'ChatAreas',
  query: { q: route.query.q, type: route.query.type, page: route.query.page },
}))
const tabs = ['session', 'audit', 'memory', 'words']
const tab = computed(() => tabs.find(value => value === route.query.tab) ?? 'session')
const snapshot = ref<SessionSnapshot>()
const sessionLoading = ref(false)
const sessionError = ref('')
const sessionRetry = ref(0)
const areaName = computed(() => snapshot.value?.metadata?.group_name || snapshot.value?.metadata?.nickname)
const title = computed(() => {
  if (!snapshot.value) return '聊天区域详情'
  return areaName.value ? String(areaName.value) : String(snapshot.value.target_id)
})

function switchTab(value: unknown) {
  if (typeof value !== 'string' || !tabs.includes(value) || value === tab.value) return
  void router.push({ query: { ...route.query, tab: value === 'session' ? undefined : value } })
}

watch([areaId, sessionRetry], async ([id], _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  snapshot.value = undefined
  sessionError.value = ''
  sessionLoading.value = true
  try {
    const result = await chatAreaDetailApi.session(id)
    if (current) snapshot.value = result.data.data
  } catch {
    if (current) sessionError.value = '加载会话快照失败'
  } finally {
    if (current) sessionLoading.value = false
  }
}, { immediate: true })
</script>

<style scoped>
@media (max-width: 600px) {
  .area-tabs :deep(.v-tab) {
    flex: 1 0 auto;
    min-width: 0;
    padding-inline: 8px;
  }
}
</style>
