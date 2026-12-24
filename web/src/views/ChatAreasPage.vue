<template>
  <div>
    <div class="page-header"><div class="page-title">聊天区域</div><div class="page-subtitle">查看群聊和私聊的会话、交互与记忆</div></div>
    <v-data-table :headers="headers" :items="items" :loading="loading">
      <template #item.area_type="{ item }">
        <v-chip size="small" variant="tonal" :color="item.area_type==='private'?'primary':'info'">{{ item.area_type==='private'?'私聊':'群聊' }}</v-chip>
      </template>
      <template #item.detail="{ item }">
        <v-btn variant="text" size="small" :to="{ name: 'ChatAreaDetail', params: { id: item.id } }">查看详情</v-btn>
      </template>
    </v-data-table>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { chatAreaApi, type ChatAreaResp } from '@/api'
import { useToastStore } from '@/stores/toast'

const toastStore = useToastStore()
const loading = ref(true); const items = ref<ChatAreaResp[]>([])
const headers = [
  { title: 'ID', key: 'id' }, { title: '类型', key: 'area_type' }, { title: '目标 QQ/群号', key: 'target_id' }, { title: '创建时间', key: 'created_at' }, { title: '', key: 'detail', sortable: false },
]

async function fetch() { loading.value = true; try { items.value = (await chatAreaApi.list()).data.data } catch { toastStore.error('获取失败') } finally { loading.value = false } }
onMounted(fetch)
</script>
