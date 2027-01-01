<template>
  <div>
    <div class="page-header">
      <h1 class="page-title">聊天区域</h1>
      <v-btn prepend-icon="mdi-refresh" variant="tonal" color="primary" :loading="loading" @click="loadAreas">
        刷新
      </v-btn>
    </div>

    <v-form class="page-filters" @submit.prevent="applyFilters">
      <v-text-field v-model="search" label="目标号码或 UUID" prepend-inner-icon="mdi-magnify"
        variant="outlined" density="compact" hide-details />
      <v-select v-model="type" :items="types" label="会话类型" variant="outlined" density="compact" hide-details />
      <v-btn type="submit" color="primary" variant="flat">查询</v-btn>
      <v-btn type="button" variant="text" :disabled="!type && !search" @click="resetFilters">重置</v-btn>
    </v-form>

    <v-alert v-if="error" type="error" variant="tonal" class="mb-4">{{ error }}</v-alert>
    <v-data-table class="scroll-table" :headers="headers" :items="filtered" :loading="loading" :page="page" :items-per-page="pageSize"
      density="comfortable" hide-default-footer no-data-text="没有匹配的聊天区域" @update:page="setPage">
      <template #item.target_id="{ item }">
        <RouterLink :to="detailRoute(item.id)" class="area-link">{{ item.target_id }}</RouterLink>
      </template>
      <template #item.area_type="{ item }">
        <v-chip size="small" variant="tonal" :color="item.area_type === 'group' ? 'primary' : 'secondary'">
          {{ item.area_type === 'group' ? '群聊' : '私聊' }}
        </v-chip>
      </template>
      <template #item.created_at="{ item }">{{ areaTime(item.created_at) }}</template>
      <template #item.id="{ item }"><span class="area-id">{{ item.id }}</span></template>
    </v-data-table>
    <v-pagination v-if="pageCount > 1" :model-value="page" :length="pageCount" :total-visible="4"
      class="mt-3" @update:model-value="setPage" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { chatAreaApi, type ChatAreaResp } from '@/api'
import { areaTime } from '@/api/chat-area'

const route = useRoute()
const router = useRouter()
const loading = ref(false)
const error = ref('')
const items = ref<ChatAreaResp[]>([])
const types = [
  { title: '全部', value: '' }, { title: '群聊', value: 'group' }, { title: '私聊', value: 'private' },
]
const headers = [
  { title: '目标 QQ / 群号', key: 'target_id' },
  { title: '类型', key: 'area_type' },
  { title: '创建时间', key: 'created_at' },
  { title: 'UUID', key: 'id', sortable: false },
]

const searchFilter = computed(() => typeof route.query.q === 'string' ? route.query.q : '')
const typeFilter = computed(() => route.query.type === 'group' || route.query.type === 'private' ? route.query.type : '')
const search = ref('')
const type = ref('')
watch([searchFilter, typeFilter], ([value, areaType]) => {
  search.value = value
  type.value = areaType
}, { immediate: true })

const filtered = computed(() => {
  const query = searchFilter.value.toLowerCase()
  return items.value.filter(area => (!typeFilter.value || area.area_type === typeFilter.value) &&
    (String(area.target_id).includes(query) || area.id.toLowerCase().includes(query)))
})
const pageSize = 15
const pageCount = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const page = computed(() => {
  const selected = Number(route.query.page)
  return Number.isSafeInteger(selected) && selected > 1 ? Math.min(selected, pageCount.value) : 1
})

function detailRoute(id: string) {
  return { name: 'ChatAreaDetail', params: { id }, query: route.query }
}

function setPage(value: number) {
  if (value === page.value) return
  void router.push({ query: { ...route.query, page: value > 1 ? String(value) : undefined } })
}

function applyFilters() {
  search.value = search.value.trim()
  void router.push({ query: { ...route.query, q: search.value || undefined, type: type.value || undefined, page: undefined } })
}

function resetFilters() {
  search.value = ''
  type.value = ''
  applyFilters()
}

async function loadAreas() {
  if (loading.value) return
  loading.value = true
  error.value = ''
  try {
    items.value = (await chatAreaApi.list()).data.data ?? []
  } catch {
    error.value = '加载聊天区域失败'
  } finally {
    loading.value = false
  }
}

onMounted(loadAreas)
</script>

<style scoped>
.area-link {
  color: rgb(var(--v-theme-primary));
  font-weight: 600;
  text-underline-offset: 0.2em;
}

.area-id {
  font-family: monospace;
  color: rgb(var(--v-theme-on-surface-variant));
  white-space: nowrap;
}
</style>
