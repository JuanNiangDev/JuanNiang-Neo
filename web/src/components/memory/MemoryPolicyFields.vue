<template>
  <div class="policy-families">
    <v-switch v-model="policy.enabled" label="启用 Memory V2" density="compact" hide-details />
    <fieldset>
      <legend>工作窗口与记忆形成</legend>
      <div class="settings-fields">
        <v-text-field v-model.number="policy.working_window" label="窗口消息数" type="number" min="0" density="compact" />
        <v-text-field v-model.number="policy.working_ttl_seconds" label="窗口 TTL（秒）" type="number" min="0" density="compact" />
        <v-text-field v-model.number="policy.formation_threshold" label="形成任务消息阈值" type="number" min="0" density="compact" />
        <v-text-field v-model.number="policy.idle_formation_seconds" label="空闲等待（秒）" type="number" min="0" density="compact" />
      </div>
    </fieldset>

    <fieldset>
      <legend>衰减与保留</legend>
      <div class="settings-fields">
        <v-text-field v-model.number="policy.short_decay_days" label="短期衰减（天）" type="number" min="0" density="compact" />
        <v-text-field v-model.number="policy.long_decay_days" label="长期衰减（天）" type="number" min="0" density="compact" />
        <v-text-field v-model.number="policy.protection_line" label="保护线" type="number" min="0" max="1" step="any" density="compact" />
        <v-text-field v-model.number="policy.dormant_threshold" label="残片阈值" type="number" min="0" max="1" step="any" density="compact" />
        <v-text-field v-model.number="policy.dormant_grace_days" label="残片宽限（天）" type="number" min="0" density="compact" />
      </div>
    </fieldset>

    <fieldset>
      <legend>插件记忆默认策略</legend>
      <div class="settings-fields">
        <v-select v-model="policy.plugin_output" label="工作记忆" :items="outputOptions" density="compact" />
        <v-select v-model="policy.plugin_long_term" label="长期记忆" :items="longTermOptions" density="compact" />
      </div>
    </fieldset>
  </div>
</template>

<script setup lang="ts">
import type { MemoryV2Policy } from '@/api'

const policy = defineModel<MemoryV2Policy>({ required: true })
const outputOptions = [{ title: '写入工作记忆', value: 'working' }, { title: '不记录', value: 'none' }]
const longTermOptions = [{ title: '插件显式提交', value: 'explicit' }, { title: '允许提取', value: 'extract' }]
</script>

<style scoped>
.policy-families { max-width: 720px; }
fieldset {
  border: 0;
  border-top: 1px solid rgba(var(--v-theme-on-surface), 0.13);
  min-width: 0;
  margin-top: 16px;
  padding-top: 10px;
}
legend { font-weight: 600; padding-inline-end: 10px; }
</style>
