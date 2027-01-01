<template>
  <v-card rounded="lg" elevation="1">
    <v-card-title class="d-flex align-center flex-wrap ga-2">
      聊天词云
      <v-spacer />
      <v-select v-model="days" :items="areaRanges" label="统计范围" hide-details density="compact" class="range" />
    </v-card-title>
    <v-card-text>
      <v-progress-linear v-if="loading" indeterminate />
      <v-alert v-else-if="error" type="error" variant="tonal">
        加载词云失败
        <template #append><v-btn variant="text" @click="retry++">重试</v-btn></template>
      </v-alert>
      <template v-else>
        <div class="text-caption text-medium-emphasis mb-3">采集始于 {{ areaTime(startedAt) }}。至少出现于 3 条消息</div>
        <div v-if="words.length" class="word-cloud">
          <button v-for="(word, index) in words" :key="word.word" type="button" :class="`word word-${index % 3}`"
            :style="{ fontSize: size(word.count) }" :aria-label="`${word.word}，${word.count} 条消息`">
            {{ word.word }}
            <v-tooltip activator="parent" location="top" open-on-hover open-on-focus open-on-click>
              {{ word.count }} 条消息
            </v-tooltip>
          </button>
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
const retry = ref(0)
const loading = ref(true)
const error = ref(false)
const words = ref<AreaWord[]>([])
const startedAt = ref('')

watch([days, retry], async ([range], _, onCleanup) => {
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
.word {
  font-weight: 600;
  overflow-wrap: anywhere;
  line-height: 1.35;
  min-height: 36px;
  max-width: 100%;
  padding-inline: 4px;
  border-radius: 4px;
}
.word:hover { background: rgba(var(--v-theme-primary), 0.1); }
.word-0 { color: rgb(var(--v-theme-primary)); }
.word-1 { color: rgb(var(--v-theme-info)); }
.word-2 { color: rgb(var(--v-theme-on-surface)); }
</style>
