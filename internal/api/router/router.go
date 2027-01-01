package router

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"JuanNiang-Neo/internal/api/middleware"
	"JuanNiang-Neo/internal/api/service"
)

func RegisterRoutes(h *server.Hertz, svc *service.Service) {
	auth := middleware.JWTAuth()
	api := h.Group("/api/v1")

	// Auth
	api.POST("/login", svc.Login)
	api.POST("/change-password", auth, svc.ChangePassword)

	// Adapter
	api.GET("/adapter", auth, svc.GetAdapterStatus)
	api.GET("/adapter/config", auth, svc.GetAdapterConfig)
	api.PUT("/adapter", auth, svc.UpdateAdapterConfig)
	api.POST("/adapter/restart", auth, svc.RestartAdapter)

	// Providers
	api.GET("/providers", auth, svc.ListProviders)
	api.GET("/providers/presets", auth, svc.ListProviderPresets)
	api.GET("/providers/:id", auth, svc.GetProvider)
	api.POST("/providers", auth, svc.AddProvider)
	api.PUT("/providers/:id", auth, svc.UpdateProvider)
	api.DELETE("/providers/:id", auth, svc.DeleteProvider)
	api.PUT("/providers/:id/toggle", auth, svc.ToggleProvider)
	api.POST("/providers/test", auth, svc.TestProvider)
	api.POST("/providers/models", auth, svc.ListProviderModels)

	// MCP
	api.GET("/mcp", auth, svc.ListMCPServers)
	api.GET("/mcp/:id", auth, svc.GetMCPServer)
	api.POST("/mcp", auth, svc.AddMCPServer)
	api.PUT("/mcp/:id", auth, svc.UpdateMCPServer)
	api.DELETE("/mcp/:id", auth, svc.DeleteMCPServer)
	api.PUT("/mcp/:id/toggle", auth, svc.ToggleMCPServer)
	api.GET("/mcp/:id/check", auth, svc.CheckMCPServer)

	// Agent Memory V2
	api.GET("/memory-v2/items", auth, svc.ListMemoryV2Items)
	api.GET("/memory-v2/status", auth, svc.GetMemoryV2Status)
	api.POST("/memory-v2/items", auth, svc.AddMemoryV2Item)
	api.GET("/memory-v2/items/:id/sources", auth, svc.ListMemoryV2Sources)
	api.DELETE("/memory-v2/items/:id", auth, svc.DisableMemoryV2Item)
	api.POST("/memory-v2/items/:id/pin", auth, svc.PinMemoryV2Item)
	api.POST("/memory-v2/items/:id/correct", auth, svc.CorrectMemoryV2Item)
	api.GET("/memory-v2/users/:userID/items", auth, svc.ListUserMemoryV2Items)
	api.POST("/memory-v2/evidence/chat-records/:id/forget", auth, svc.ForgetMemoryV2Evidence)
	api.GET("/memory-v2/policies/:chatAreaID", auth, svc.GetMemoryV2Policy)
	api.PUT("/memory-v2/policies/:chatAreaID", auth, svc.SaveMemoryV2Policy)
	api.GET("/memory-v2/persona/:id", auth, svc.GetMemoryV2Persona)
	api.PUT("/memory-v2/persona/:id", auth, svc.UpdateMemoryV2Persona)
	api.PUT("/memory-v2/persona/:id/toggle", auth, svc.ToggleMemoryV2Persona)
	api.DELETE("/memory-v2/persona/:id", auth, svc.DeleteMemoryV2Persona)
	api.GET("/memory-v2/persona", auth, svc.ListMemoryV2Persona)
	api.POST("/memory-v2/persona", auth, svc.SaveMemoryV2Persona)
	api.GET("/memory-v2/plugin-items", auth, svc.ListMemoryV2Items)
	api.GET("/memory-v2/plugin-executions", auth, svc.ListMemoryV2PluginExecutions)
	api.GET("/memory-v2/plugin-policies/catalog", auth, svc.ListPluginMemoryCatalog)
	api.GET("/memory-v2/plugin-policies", auth, svc.ListMemoryV2PluginPolicies)
	api.PUT("/memory-v2/plugin-policies/:ppid", auth, svc.SaveMemoryV2PluginPolicy)
	api.POST("/memory-v2/chat-areas/:chatAreaID/forget", auth, svc.ForgetMemoryV2ChatArea)
	api.POST("/memory-v2/chat-areas/:chatAreaID/rebuild-namespace", auth, svc.RebuildMemoryV2Namespace)
	api.GET("/memory-v2/outbox", auth, svc.ListMemoryV2Outbox)
	api.POST("/memory-v2/outbox/:id/retry", auth, svc.RetryMemoryV2Outbox)

	// Prompts
	api.GET("/prompts", auth, svc.ListPrompts)
	api.GET("/prompts/preview", auth, svc.PreviewPrompt)
	api.POST("/prompts", auth, svc.AddPrompt)
	api.PUT("/prompts/:id", auth, svc.UpdatePrompt)
	api.DELETE("/prompts/:id", auth, svc.DeletePrompt)
	api.PUT("/prompts/:id/toggle", auth, svc.TogglePrompt)

	// Sessions
	api.GET("/sessions", auth, svc.ListSessions)
	api.GET("/sessions/:id", auth, svc.GetSession)
	api.DELETE("/sessions/:id", auth, svc.DeleteSession)

	// Skills
	api.GET("/skills", auth, svc.ListSkills)
	api.POST("/skills", auth, svc.AddSkill)
	api.PUT("/skills/:id", auth, svc.UpdateSkill)
	api.DELETE("/skills/:id", auth, svc.DeleteSkill)

	// Tools
	api.GET("/tools", auth, svc.ListTools)
	api.PUT("/tools/:id/toggle", auth, svc.ToggleTool)
	api.PUT("/tools/:id/admin-only", auth, svc.UpdateToolAdminOnly)

	// Plugins
	api.GET("/plugins", auth, svc.ListPlugins)
	api.POST("/plugins/upload", auth, svc.UploadPlugin)
	api.POST("/plugins/reload", auth, svc.ReloadAllPlugins)
	api.PUT("/plugins/:id/toggle", auth, svc.TogglePlugin)
	api.DELETE("/plugins/:id", auth, svc.DeletePlugin)
	api.POST("/plugins/:id/reload", auth, svc.ReloadPlugin)
	api.GET("/plugins/:id/config", auth, svc.GetPluginConfig)
	api.PUT("/plugins/:id/config", auth, svc.SavePluginConfig)
	api.GET("/plugins/:id/readme", auth, svc.GetPluginReadme)
	api.GET("/plugins/:id/avatar", auth, svc.GetPluginAvatar)

	// Plugin Store（商店浏览 / 安装 / 镜像源管理）
	api.GET("/plugin-store", auth, svc.StoreList)
	api.GET("/plugin-store/readme", auth, svc.StoreReadme)
	api.GET("/plugin-store/avatar", auth, svc.StoreAvatar)
	api.POST("/plugin-store/install", auth, svc.StoreInstall)
	api.GET("/plugin-store/config", auth, svc.StoreConfigGet)
	api.PUT("/plugin-store/config", auth, svc.StoreConfigUpdate)
	api.POST("/plugin-store/mirror", auth, svc.StoreMirrorAdd)
	api.POST("/plugin-store/mirror/test", auth, svc.StoreMirrorTest)
	api.POST("/plugin-store/mirror/select", auth, svc.StoreMirrorSelect)
	api.DELETE("/plugin-store/mirror", auth, svc.StoreMirrorRemove)

	// ACL
	api.GET("/acl", auth, svc.ListACLRules)
	api.POST("/acl", auth, svc.AddACLRule)
	api.DELETE("/acl/:id", auth, svc.DeleteACLRule)

	// Chat Records
	api.GET("/chat-records/:chatAreaID", auth, svc.GetChatRecords)
	api.GET("/chat-records/:chatAreaID/token-usage", auth, svc.GetChatAreaTokenUsage)

	// Overview
	api.GET("/overview", auth, svc.GetOverview)
	api.GET("/overview/daily-token-usage", auth, svc.GetDailyTokenUsage)

	// Chat Areas
	api.GET("/chat-areas", auth, svc.GetChatAreas)
	api.GET("/chat-areas/:id/session", auth, svc.GetAreaSession)
	api.POST("/chat-areas/:id/session/refresh", auth, svc.RefreshAreaSession)
	api.GET("/chat-areas/:id/statistics", auth, svc.GetAreaStatistics)
	api.GET("/chat-areas/:id/word-cloud", auth, svc.GetAreaWordCloud)
	api.GET("/chat-areas/:id/interactions", auth, svc.ListAreaInteractions)
	api.GET("/chat-areas/:id/interactions/:interactionID", auth, svc.GetAreaInteraction)
	api.GET("/chat-areas/:id/archive", auth, svc.GetAreaArchive)
	api.GET("/chat-areas/:id/evidence", auth, svc.ListAreaEvidence)
	api.GET("/chat-areas/:id/evidence/:recordID", auth, svc.GetAreaEvidence)
	api.POST("/chat-areas/:id/evidence/:recordID/forget", auth, svc.ForgetAreaEvidence)

	// Health
	h.GET("/health", func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]string{"status": "ok"})
	})

	// T2I
	api.GET("/t2i/config", auth, svc.GetT2IConfig)
	api.PUT("/t2i/config", auth, svc.UpdateT2IConfig)
	api.GET("/t2i/health", auth, svc.CheckT2IHealth)
	api.GET("/t2i/styles", auth, svc.GetT2IStyles)

	// Sandbox
	api.GET("/sandbox/config", auth, svc.GetSandboxConfig)
	api.PUT("/sandbox/config", auth, svc.UpdateSandboxConfig)
	api.GET("/sandbox/health", auth, svc.CheckSandboxHealth)

	// RAG（向量检索服务）
	api.GET("/rag/config", auth, svc.GetRAGConfig)
	api.PUT("/rag/config", auth, svc.UpdateRAGConfig)
	api.GET("/rag/health", auth, svc.CheckRAGHealth)
	api.GET("/rag/info", auth, svc.GetRAGInfo)

	// Webhook
	api.GET("/webhook/config", auth, svc.GetWebhookConfig)
	api.PUT("/webhook/config", auth, svc.UpdateWebhookConfig)

	// Logs
	api.GET("/logs", auth, svc.GetLogs)
	api.GET("/logs/stream", auth, svc.StreamLogs)

	// Agent 活跃循环（原后台任务页改造）
	api.GET("/agent/loops", auth, svc.ListAgentLoops)

	// CronJob
	api.GET("/cronjobs", auth, svc.ListCronJobs)
	api.GET("/cronjobs/:id", auth, svc.GetCronJob)
	api.POST("/cronjobs", auth, svc.AddCronJob)
	api.PUT("/cronjobs/:id", auth, svc.UpdateCronJob)
	api.DELETE("/cronjobs/:id", auth, svc.DeleteCronJob)
	api.PUT("/cronjobs/:id/toggle", auth, svc.ToggleCronJob)

	// Reply Strategy
	api.GET("/reply-strategy", auth, svc.GetReplyStrategy)
	api.PUT("/reply-strategy", auth, svc.UpdateReplyStrategy)

	// Knowledge 知识库
	// 知识库
	api.GET("/knowledge", auth, svc.ListKnowledge)
	api.GET("/knowledge/:id", auth, svc.GetKnowledge)
	api.POST("/knowledge", auth, svc.AddKnowledge)
	api.PUT("/knowledge/:id", auth, svc.UpdateKnowledge)
	api.DELETE("/knowledge/:id", auth, svc.DeleteKnowledge)
	api.POST("/knowledge/:id/re-extract", auth, svc.ReExtractKnowledge)
	api.POST("/knowledge/vector-sync", auth, svc.SyncKnowledgeVector)
	api.GET("/knowledge/vector-sync/stream", auth, svc.SyncKnowledgeVectorStream)

	// 图床
	api.GET("/images", auth, svc.ListImages)
	api.GET("/images/:id", auth, svc.GetImage)
	api.GET("/images/:id/file", auth, svc.GetImageFile)
	api.POST("/images", auth, svc.UploadImage)
	api.PUT("/images/:id", auth, svc.UpdateImage)
	api.DELETE("/images/:id", auth, svc.DeleteImage)
	api.GET("/image-folders", auth, svc.ListImageFolders)
	api.POST("/image-folders", auth, svc.CreateImageFolder)
	api.DELETE("/image-folders/:id", auth, svc.DeleteImageFolder)

	// 表情包库
	api.GET("/stickers", auth, svc.ListStickers)
	api.GET("/stickers/:id", auth, svc.GetSticker)
	api.POST("/stickers", auth, svc.CreateSticker)
	api.PUT("/stickers/:id", auth, svc.UpdateSticker)
	api.DELETE("/stickers/:id", auth, svc.DeleteSticker)
	api.GET("/sticker-tags", auth, svc.ListStickerTags)
	api.POST("/sticker-tags", auth, svc.CreateStickerTag)
	api.DELETE("/sticker-tags/:id", auth, svc.DeleteStickerTag)

	// 摸鱼人日历（独立于 CronJob）
	api.GET("/fish-calendar/config", auth, svc.GetFishCalendarConfig)
	api.PUT("/fish-calendar/config", auth, svc.UpdateFishCalendarConfig)
	api.POST("/fish-calendar/trigger", auth, svc.TriggerFishCalendar)
	api.GET("/fish-calendar/affairs", auth, svc.ListFishCalendarAffairs)
	api.PUT("/fish-calendar/affairs", auth, svc.SetFishCalendarAffair)

	// 定时消息（独立调度器）
	api.GET("/scheduled-messages", auth, svc.ListScheduledMessages)
	api.GET("/scheduled-messages/:id", auth, svc.GetScheduledMessage)
	api.POST("/scheduled-messages", auth, svc.AddScheduledMessage)
	api.PUT("/scheduled-messages/:id", auth, svc.UpdateScheduledMessage)
	api.DELETE("/scheduled-messages/:id", auth, svc.DeleteScheduledMessage)
	api.PUT("/scheduled-messages/:id/toggle", auth, svc.ToggleScheduledMessage)
	api.POST("/scheduled-messages/:id/trigger", auth, svc.TriggerScheduledMessage)

	// 群管理（系统级功能）
	api.GET("/group-mgr/config", auth, svc.GetGroupMgrConfig)
	api.PUT("/group-mgr/config", auth, svc.UpdateGroupMgrConfig)
	api.GET("/group-mgr/words", auth, svc.ListGroupMgrWords)
	api.POST("/group-mgr/words", auth, svc.AddGroupMgrWord)
	api.DELETE("/group-mgr/words/:id", auth, svc.DeleteGroupMgrWord)
	api.POST("/group-mgr/words/import", auth, svc.ImportGroupMgrWords)
	api.POST("/group-mgr/sync-rag", auth, svc.SyncGroupMgrRAG)
	api.GET("/group-mgr/sync-rag/stream", auth, svc.SyncGroupMgrRAGStream)
	api.GET("/group-mgr/samples", auth, svc.ListGroupMgrSamples)
	api.DELETE("/group-mgr/samples/:id", auth, svc.DeleteGroupMgrSample)
	api.POST("/group-mgr/phrases", auth, svc.AddGroupMgrPhrase)
	api.POST("/group-mgr/phrases/import", auth, svc.ImportGroupMgrPhrases)
	api.GET("/group-mgr/violations", auth, svc.ListGroupMgrViolations)
	api.DELETE("/group-mgr/violations/:id", auth, svc.DeleteGroupMgrViolation)
	api.GET("/group-mgr/whitelist", auth, svc.GetGroupMgrWhitelist)
	api.PUT("/group-mgr/whitelist", auth, svc.UpdateGroupMgrWhitelist)
	api.GET("/group-mgr/admins", auth, svc.GetGroupMgrAdmins)
	api.PUT("/group-mgr/admins", auth, svc.UpdateGroupMgrAdmins)
	api.POST("/group-mgr/admins/sync-from-adapter", auth, svc.SyncGroupMgrAdminsFromAdapter)
	api.GET("/group-mgr/stats", auth, svc.GetGroupMgrStats)
	api.POST("/group-mgr/test", auth, svc.TestGroupMgr)
	api.GET("/group-mgr/activity/config", auth, svc.GetGroupActivityConfig)
	api.PUT("/group-mgr/activity/config", auth, svc.UpdateGroupActivityConfig)
	api.GET("/group-mgr/activity/groups", auth, svc.GetGroupActivityGroups)
	api.GET("/group-mgr/activity/records", auth, svc.ListGroupActivityRecords)
	api.GET("/group-mgr/activity/records/:id", auth, svc.GetGroupActivityRecord)
	api.GET("/group-mgr/activity/actions", auth, svc.ListGroupManagementActions)
	// 加群审核（AI 攒批审核，待审/记录/配置）
	api.GET("/group-mgr/join-review/requests", auth, svc.ListJoinReviewRequests)
	api.POST("/group-mgr/join-review/requests/:id/decision", auth, svc.DecideJoinReviewRequest)
	api.GET("/group-mgr/join-review/records", auth, svc.ListJoinReviewRecords)
	api.GET("/group-mgr/join-review/config", auth, svc.GetJoinReviewConfig)
	api.PUT("/group-mgr/join-review/config", auth, svc.UpdateJoinReviewConfig)
}
