import { createRouter, createWebHashHistory } from 'vue-router'
import DefaultLayout from '@/layouts/DefaultLayout.vue'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/login',
      name: 'Login',
      component: () => import('@/views/LoginPage.vue'),
      meta: { requiresAuth: false },
    },
    {
      path: '/',
      component: DefaultLayout,
      meta: { requiresAuth: true },
      redirect: '/dashboard',
      children: [
        { path: 'dashboard', name: 'Dashboard', component: () => import('@/views/DashboardPage.vue') },
        { path: 'reply-strategy', name: 'ReplyStrategy', component: () => import('@/views/ReplyStrategyPage.vue') },
        { path: 'adapter', name: 'Adapter', component: () => import('@/views/AdapterPage.vue') },
        { path: 'providers', name: 'Providers', component: () => import('@/views/ProvidersPage.vue') },
        { path: 'mcp', name: 'MCP', component: () => import('@/views/MCPPage.vue') },
        { path: 'plugins', name: 'Plugins', component: () => import('@/views/PluginsPage.vue') },
        { path: 'plugin-store', name: 'PluginStore', component: () => import('@/views/PluginStorePage.vue') },
        { path: 'prompts', name: 'Prompts', component: () => import('@/views/PromptsPage.vue') },
        { path: 'skills', name: 'Skills', component: () => import('@/views/SkillsPage.vue') },
        { path: 'sessions', name: 'Sessions', component: () => import('@/views/SessionsPage.vue') },
        { path: 'tools', name: 'Tools', component: () => import('@/views/ToolsPage.vue') },
        { path: 'acl', name: 'ACL', component: () => import('@/views/ACLPage.vue') },
        { path: 'chat-areas', name: 'ChatAreas', component: () => import('@/views/ChatAreasPage.vue') },
        { path: 'chat-areas/:id', name: 'ChatAreaDetail', component: () => import('@/views/ChatAreaDetailPage.vue') },
        { path: 'chat-records', name: 'ChatRecords', component: () => import('@/views/ChatRecordsPage.vue') },
        { path: 'memory', name: 'Memory', redirect: '/memory-v2' },
        { path: 'memory-v2', name: 'MemoryV2', component: () => import('@/views/MemoryV2Page.vue') },
        { path: 'knowledge', name: 'Knowledge', component: () => import('@/views/KnowledgePage.vue') },
        { path: 't2i', name: 'T2I', component: () => import('@/views/T2IPage.vue') },
        { path: 'sandbox', name: 'Sandbox', component: () => import('@/views/SandboxPage.vue') },
        { path: 'rag', name: 'RAG', component: () => import('@/views/RAGPage.vue') },
        { path: 'webhook', name: 'Webhook', component: () => import('@/views/WebhookPage.vue') },
        { path: 'logs', name: 'Logs', component: () => import('@/views/LogsPage.vue') },
        { path: 'settings', name: 'Settings', component: () => import('@/views/SettingsPage.vue') },
		{ path: 'agent-loops', name: 'AgentLoops', component: () => import('@/views/AgentLoopsPage.vue') },
		{ path: 'cronjobs', name: 'CronJobs', component: () => import('@/views/CronJobsPage.vue') },
		// 高级功能（占位）
		{ path: 'advanced/image-host', name: 'ImageHost', component: () => import('@/views/ImageHostPage.vue') },
		{ path: 'advanced/stickers', name: 'StickerLibrary', component: () => import('@/views/StickerLibraryPage.vue') },
		{ path: 'advanced/fish-calendar', name: 'FishCalendar', component: () => import('@/views/FishCalendarPage.vue') },
		{ path: 'advanced/scheduled-messages', name: 'ScheduledMessages', component: () => import('@/views/ScheduledMessagesPage.vue') },
		{ path: 'advanced/group-mgr', name: 'GroupMgr', component: () => import('@/views/GroupMgrPage.vue') },
      ],
    },
  ],
})

router.beforeEach((to, _from, next) => {
  if (to.path === '/memory-v2' && to.query.memorySection === 'persona') {
    return next({path:'/prompts', query: {persona:to.query.memoryPanel === 'autobiographical' ? 'autobiographical' : to.query.memoryPanel === 'learned_style' ? 'learned_style' : undefined}})
  }
  const token = localStorage.getItem('token')
  if (to.meta.requiresAuth !== false && !token) {
    useAuthStore().returnUrl = to.fullPath
    return next('/login')
  }
  if (to.path === '/login' && token) {
    return next('/dashboard')
  }
  next()
})

export default router
