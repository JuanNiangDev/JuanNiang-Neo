<template>
  <v-layout class="console-layout">
    <!-- Sidebar -->
    <AppSidebar />

    <!-- Header -->
    <AppHeader />

    <!-- Main Content -->
    <v-main class="console-main">
      <v-container fluid class="page-wrapper">
        <RouterView />
      </v-container>
    </v-main>
  </v-layout>
</template>

<script setup lang="ts">
import { RouterView } from 'vue-router'
import AppHeader from './AppHeader.vue'
import AppSidebar from './AppSidebar.vue'
</script>

<style>
.console-layout,
.console-main {
  height: 100dvh;
}

.console-main {
  overflow-y: auto;
}

/* 确保 html/body/#app 高度全占, 不让默认 margin 撑出滚动条 */
html, body, #app {
  height: 100%;
  margin: 0;
  padding: 0;
}
</style>