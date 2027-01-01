<template>
  <v-app-bar elevation="0" height="64" class="top-header" color="header-bg">
    <v-btn icon="mdi-menu" variant="text" size="small" class="ms-2" aria-label="切换导航"
      :aria-expanded="appStore.sidebarOpen" @click="appStore.toggleSidebar()" />

    <span v-if="$vuetify.display.mobile || !appStore.sidebarOpen" class="ms-2 d-flex align-center ga-2 text-subtitle-2 font-weight-bold">
      <img src="/login-logo.webp" alt="" width="28" height="28" />
      <span class="brand-wordmark console-wordmark">JuanNiang-Neo</span>
    </span>

    <v-spacer />

    <ThemeModeMenu class="me-2" />

    <v-menu offset="12" location="bottom end">
      <template #activator="{ props }">
        <v-btn v-bind="props" variant="text" class="me-3" aria-label="账户菜单" style="min-width: 0; padding: 0 6px; height: 46px">
          <v-avatar size="34" class="me-2" color="surface-variant" aria-hidden="true">
            <v-icon icon="mdi-account-outline" size="20" />
          </v-avatar>
          <span class="text-body-2 font-weight-medium hidden-xs">{{ username || 'Admin' }}</span>
          <v-icon size="16" class="ms-1">mdi-chevron-down</v-icon>
        </v-btn>
      </template>
      <v-card rounded="lg" min-width="180" elevation="8">
        <v-list density="compact" class="pa-1">
          <v-list-item prepend-icon="mdi-account-circle-outline" :title="username || 'Admin'" subtitle="管理员" />
          <v-divider class="my-1" />
          <v-list-item prepend-icon="mdi-key-change" title="修改密码" @click="appStore.passwordDialogOpen = true" />
          <v-divider class="my-1" />
          <v-list-item prepend-icon="mdi-logout" title="退出登录" @click="handleLogout" />
        </v-list>
      </v-card>
    </v-menu>
  </v-app-bar>
  <ChangePasswordDialog v-model="appStore.passwordDialogOpen" />
</template>

<script setup lang="ts">
import { ref } from 'vue'
import ChangePasswordDialog from '@/components/shared/ChangePasswordDialog.vue'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import ThemeModeMenu from '@/components/shared/ThemeModeMenu.vue'

const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()

const username = ref(localStorage.getItem('username') || 'Admin')

function handleLogout() {
  authStore.logout()
  router.push('/login')
}
</script>
