import { defineStore } from 'pinia'
import { ref } from 'vue'

export const useAppStore = defineStore('app', () => {
  const sidebarOpen = ref(true)
  const passwordDialogOpen = ref(false)

  function toggleSidebar() { sidebarOpen.value = !sidebarOpen.value }
  function setSidebar(v: boolean) { sidebarOpen.value = v }

  return { passwordDialogOpen, sidebarOpen, toggleSidebar, setSidebar }
})
