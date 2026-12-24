package service

import (
	"context"
	"strconv"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"

	"JuanNiang-Neo/internal/api/dto"
	"JuanNiang-Neo/internal/memory/modules"
)

func (s *Service) memoryV2Unavailable(c *app.RequestContext) bool {
	if s.MemoryV2 != nil && s.MemoryV2.Service != nil {
		return false
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: "Memory V2 未初始化"}))
	return true
}

func memoryV2IntQuery(c *app.RequestContext, key string, fallback int) int {
	value, err := strconv.Atoi(string(c.Query(key)))
	if err != nil {
		return fallback
	}
	return value
}

func (s *Service) ListMemoryV2Items(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	items, total, err := s.MemoryV2.Service.ListMemory(ctx,
		string(c.Query("chat_area_id")), string(c.Query("ppid")), string(c.Query("execution_id")),
		string(c.Query("kind")), string(c.Query("status")),
		memoryV2IntQuery(c, "limit", 100), memoryV2IntQuery(c, "offset", 0))
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]any{"total": total, "list": items}))
}

func (s *Service) GetMemoryV2Status(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	status, err := s.MemoryV2.Service.GetMigrationStatus(ctx)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, status))
}

func (s *Service) AddMemoryV2Item(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var item modules.MemoryItem
	if err := c.BindJSON(&item); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	if err := s.MemoryV2.Service.AddMemory(ctx, true, item); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, nil))
}

func (s *Service) ListMemoryV2Sources(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	sources, err := s.MemoryV2.Service.ListSources(ctx, c.Param("id"))
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, sources))
}

func (s *Service) DisableMemoryV2Item(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	if err := s.MemoryV2.Service.DisableMemory(ctx, c.Param("id")); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, nil))
}

func (s *Service) PinMemoryV2Item(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var request struct {
		Pinned bool `json:"pinned"`
	}
	if err := c.BindJSON(&request); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	if err := s.MemoryV2.Service.SetMemoryPinned(ctx, 0, true, c.Param("id"), request.Pinned); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, nil))
}

func (s *Service) CorrectMemoryV2Item(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var request struct {
		Content string `json:"content"`
	}
	if err := c.BindJSON(&request); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	item, err := s.MemoryV2.Service.CorrectUserMemory(ctx, 0, true, c.Param("id"), request.Content)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, item))
}

func (s *Service) ListUserMemoryV2Items(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	userID, err := strconv.ParseInt(c.Param("userID"), 10, 64)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: "invalid userID"}))
		return
	}
	items, total, err := s.MemoryV2.Service.ListUserMemory(
		ctx, string(c.Query("chat_area_id")), userID,
		memoryV2IntQuery(c, "limit", 100), memoryV2IntQuery(c, "offset", 0),
	)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]any{"total": total, "list": items}))
}

func (s *Service) ForgetMemoryV2Evidence(ctx context.Context, c *app.RequestContext) {
	recordID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || recordID <= 0 {
		areaBadRequest(c, "invalid chat record id")
		return
	}
	s.forgetEvidence(ctx, c, recordID)
}

func (s *Service) GetMemoryV2Policy(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	areaID := c.Param("chatAreaID")
	if areaID == "_global" {
		areaID = ""
	}
	policy, err := s.MemoryV2.Service.GetPolicy(ctx, areaID)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, policy))
}

func (s *Service) SaveMemoryV2Policy(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var policy modules.MemoryPolicy
	if err := c.BindJSON(&policy); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	areaID := c.Param("chatAreaID")
	policy.ID = "" // scope_key 是唯一管理键，禁止把 fallback global 的主键改作 ChatArea。
	if areaID == "_global" {
		policy.ChatAreaID, policy.ScopeKey = "", "global"
	} else {
		policy.ChatAreaID, policy.ScopeKey = areaID, "chat_area:"+areaID
	}
	if err := s.MemoryV2.Service.SavePolicy(ctx, &policy); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, policy))
}

func (s *Service) ListMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	items, err := s.MemoryV2.Service.ListPersona(ctx)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, items))
}

func (s *Service) SaveMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var item modules.AgentPersonaItem
	if err := c.BindJSON(&item); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	item.ID = ""
	item.Source = "admin"
	if err := s.MemoryV2.Service.ManagePersona(ctx, true, item); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, nil))
}

func (s *Service) ListMemoryV2PluginPolicies(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	policies, err := s.MemoryV2.Service.ListPluginPolicies(ctx)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, policies))
}

func (s *Service) ListMemoryV2PluginExecutions(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	items, total, err := s.MemoryV2.Service.ListPluginExecutions(
		ctx, string(c.Query("chat_area_id")), string(c.Query("ppid")), string(c.Query("status")),
		memoryV2IntQuery(c, "limit", 100), memoryV2IntQuery(c, "offset", 0),
	)
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]any{"total": total, "list": items}))
}

func (s *Service) SaveMemoryV2PluginPolicy(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	var policy modules.PluginMemoryPolicy
	if err := c.BindJSON(&policy); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	policy.PluginPPID = c.Param("ppid")
	if err := s.MemoryV2.Service.SavePluginPolicy(ctx, &policy); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, policy))
}

func (s *Service) ForgetMemoryV2ChatArea(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	if err := s.MemoryV2.Service.ForgetChatArea(ctx, c.Param("chatAreaID")); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, nil))
}

func (s *Service) RebuildMemoryV2Namespace(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	if err := s.MemoryV2.Service.QueueNamespaceRebuild(ctx, c.Param("chatAreaID")); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]string{"status": "queued"}))
}

func (s *Service) ListMemoryV2Outbox(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	items, err := s.MemoryV2.Service.ListOutbox(ctx, string(c.Query("status")), memoryV2IntQuery(c, "limit", 100))
	if err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, items))
}

func (s *Service) RetryMemoryV2Outbox(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	if err := s.MemoryV2.Service.RetryOutbox(ctx, c.Param("id")); err != nil {
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: err.Error()}))
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]string{"status": "queued"}))
}

// GetMemoryV2Persona 返回可编辑的表达风格或自传记忆。
func (s *Service) GetMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	item, err := s.MemoryV2.Service.GetPersona(ctx, c.Param("id"))
	areaResponse(c, item, err)
}

// UpdateMemoryV2Persona 修改已有条目的内容和状态，保留原始来源。
func (s *Service) UpdateMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	existing, err := s.MemoryV2.Service.GetPersona(ctx, c.Param("id"))
	if err != nil {
		areaResponse(c, nil, err)
		return
	}
	var input struct {
		Content    string               `json:"content"`
		Status     modules.MemoryStatus `json:"status"`
		Confidence float64              `json:"confidence"`
	}
	if err := c.BindJSON(&input); err != nil {
		areaBadRequest(c, "无效的人格条目")
		return
	}
	existing.Content, existing.Status, existing.Confidence = input.Content, input.Status, input.Confidence
	areaResponse(c, nil, s.MemoryV2.Service.ManagePersona(ctx, true, *existing))
}

// ToggleMemoryV2Persona 审核激活或停用表达风格与自传。
func (s *Service) ToggleMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	item, err := s.MemoryV2.Service.GetPersona(ctx, c.Param("id"))
	if err != nil {
		areaResponse(c, nil, err)
		return
	}
	var input struct {
		Active bool `json:"is_active"`
	}
	if err := c.BindJSON(&input); err != nil {
		areaBadRequest(c, "无效的启停状态")
		return
	}
	item.Status = modules.StatusDisabled
	if input.Active {
		item.Status = modules.StatusActive
	}
	areaResponse(c, nil, s.MemoryV2.Service.ManagePersona(ctx, true, *item))
}

// DeleteMemoryV2Persona 软删除人格记忆条目。
func (s *Service) DeleteMemoryV2Persona(ctx context.Context, c *app.RequestContext) {
	if s.memoryV2Unavailable(c) {
		return
	}
	areaResponse(c, nil, s.MemoryV2.Service.DeletePersona(ctx, c.Param("id")))
}
