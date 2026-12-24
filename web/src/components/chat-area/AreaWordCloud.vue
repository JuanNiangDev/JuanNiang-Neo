<template>
  <v-card rounded="lg" elevation="1">
    <v-card-title class="d-flex align-center flex-wrap ga-2">
      聊天词云
      <v-spacer />
      <v-select v-model="days" :items="areaRanges" label="统计范围" hide-details density="compact" class="range" />
    </v-card-title>
    <v-card-text>
      <v-progress-linear v-if="loading" indeterminate />
      <v-alert v-else-if="error" type="error" variant="tonal">加载词云失败</v-alert>
      <template v-else>
        <div class="text-caption text-medium-emphasis mb-3">采集始于 {{ areaTime(startedAt) }}。显示至少在 3 条消息中出现的中文词。</div>
        <div v-if="words.length" class="word-cloud">
          <span v-for="(word, index) in words" :key="word.word" :class="`word word-${index % 3}`" :style="{ fontSize: size(word.count) }">
            {{ word.word }}
            <v-tooltip activator="parent" location="top">{{ word.count }} 条消息</v-tooltip>
          </span>
        </div>
        <div v-else class="text-medium-emphasis py-8 text-center">该时间范围内暂无足够词频</div>
      </template>
    </v-card-text>
  </v-card>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { areaRanges, areaTime, chatAreaDetailApi, type AreaWord } from '@/api/chat-area'

const props = defineProps<{ areaId: string }>()
const days = ref(30)
const loading = ref(true)
const error = ref(false)
const words = ref<AreaWord[]>([])
const startedAt = ref('')

watch(days, async (range, _, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  loading.value = true
  error.value = false
  try {
    const response = await chatAreaDetailApi.words(props.areaId, range)
    if (!current) return
    words.value = response.data.data.words
    startedAt.value = response.data.data.started_at
  } catch {
    if (current) error.value = true
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })

function size(count: number) {
  const max = words.value[0]?.count ?? count
  return `${0.9 + 2 * (Math.log1p(count) / Math.log1p(max)) ** 2}rem`
}
</script>

<style scoped>
.range { max-width: 160px; }
.word-cloud { display: flex; flex-wrap: wrap; justify-content: center; align-items: baseline; gap: 0.4rem 1rem; padding: 1.5rem 0.5rem; }
.word { font-weight: 600; overflow-wrap: anywhere; line-height: 1.35; }
.word-0 { color: rgb(var(--v-theme-primary)); }
.word-1 { color: rgb(var(--v-theme-info)); }
.word-2 { color: rgb(var(--v-theme-on-surface)); }
</style>
