<template>
  <v-card variant="outlined" class="settings-card">
    <div class="settings-card-heading">
      <h2>{{ title }}</h2>
      <slot name="heading" />
    </div>
    <v-card-text v-if="loading && !ready">
      <v-skeleton-loader type="text@3" />
    </v-card-text>
    <v-card-text v-else-if="!ready && loadError">
      <v-alert type="error" variant="tonal" density="compact" class="mb-3">{{ loadError }}</v-alert>
      <v-btn variant="tonal" @click="emit('retry')">重试</v-btn>
    </v-card-text>
    <v-form v-else-if="ready" :disabled="saving || loading" @submit.prevent="emit('save')">
      <v-card-text>
        <slot />
        <v-alert v-if="saveError" type="error" variant="tonal" density="compact" class="mt-3" role="alert">{{ saveError }}</v-alert>
      </v-card-text>
      <v-divider />
      <v-card-actions class="settings-card-actions">
        <slot name="actions">
          <v-btn type="submit" color="primary" variant="flat" :disabled="loading" :loading="saving">{{ saveLabel }}</v-btn>
        </slot>
      </v-card-actions>
    </v-form>
  </v-card>
</template>

<script setup lang="ts">
withDefaults(defineProps<{
  title: string
  ready?: boolean
  loading?: boolean
  saving?: boolean
  loadError?: string
  saveError?: string
  saveLabel?: string
}>(), { ready: true, saveLabel: '保存配置' })

const emit = defineEmits<{ save: []; retry: [] }>()
</script>
