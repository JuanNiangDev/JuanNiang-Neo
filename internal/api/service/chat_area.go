package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"JuanNiang-Neo/internal/api/dto"
	"JuanNiang-Neo/internal/chatarea"
	audit "JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	memoryv2 "JuanNiang-Neo/internal/memory"
)

var areaNotFound = dto.Response{Status: 40057, Info: "聊天区域或记录不存在"}

func areaBadRequest(c *app.RequestContext, detail string) {
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.BindJSONErr, dto.ErrorDetail{ErrorDetail: detail}))
}

func areaResponse(c *app.RequestContext, data any, err error) {
	switch {
	case err == nil:
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, data))
	case errors.Is(err, gorm.ErrRecordNotFound):
		c.JSON(consts.StatusOK, dto.GenFinalResponse(areaNotFound, nil))
	default:
		c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: "ChatArea 操作失败"}))
	}
}

func (s *Service) areaRequest(ctx context.Context, c *app.RequestContext) *models.ChatArea {
	if s.ChatAreas == nil {
		areaResponse(c, nil, errors.New("chatarea unavailable"))
		return nil
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		areaBadRequest(c, "无效的 ChatArea ID")
		return nil
	}
	area, err := s.ChatAreas.Lookup(ctx, id.String())
	if err != nil {
		areaResponse(c, nil, err)
		return nil
	}
	return area
}

func (s *Service) GetAreaSession(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	s.ChatAreas.RequestSnapshot(*area)
	out, err := s.ChatAreas.Snapshot(ctx, *area)
	areaResponse(c, out, err)
}

func (s *Service) RefreshAreaSession(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	out, err := s.ChatAreas.Refresh(ctx, *area)
	areaResponse(c, out, err)
}

func areaDays(c *app.RequestContext) int {
	switch string(c.Query("days")) {
	case "", "30":
		return 30
	case "7":
		return 7
	case "90":
		return 90
	}
	areaBadRequest(c, "时间范围须为 7、30 或 90 天")
	return 0
}

func (s *Service) GetAreaStatistics(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	days := areaDays(c)
	if days == 0 {
		return
	}
	out, err := s.ChatAreas.Statistics(ctx, *area, time.Now(), days)
	areaResponse(c, out, err)
}

func (s *Service) GetAreaWordCloud(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	days := areaDays(c)
	if days == 0 {
		return
	}
	words, startedAt, err := s.ChatAreas.WordCloud(ctx, area.ID, time.Now(), days)
	areaResponse(c, map[string]any{"started_at": startedAt, "words": words}, err)
}

func areaPage(c *app.RequestContext) (int, int, bool) {
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 {
		areaBadRequest(c, "limit 须为 1 至 100，offset 须为非负整数")
		return 0, 0, false
	}
	return limit, offset, true
}

func areaTime(c *app.RequestContext, field string) (time.Time, bool) {
	value := string(c.Query(field))
	if value == "" {
		return time.Time{}, true
	}
	stamp, err := time.Parse(time.RFC3339, value)
	if err != nil {
		areaBadRequest(c, field+" 须为 RFC3339 时间")
		return time.Time{}, false
	}
	return stamp, true
}

func (s *Service) ListAreaInteractions(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	limit, offset, ok := areaPage(c)
	if !ok {
		return
	}
	kind := string(c.Query("kind"))
	if kind != "" && kind != audit.Agent && kind != audit.Plugin {
		areaBadRequest(c, "kind 须为 agent 或 plugin")
		return
	}
	from, ok := areaTime(c, "from")
	if !ok {
		return
	}
	through, ok := areaTime(c, "through")
	if !ok {
		return
	}
	if !from.IsZero() && !through.IsZero() && !from.Before(through) {
		areaBadRequest(c, "from 须早于 through")
		return
	}
	filter := audit.Filter{Kind: kind, Status: string(c.Query("status")), From: from, Through: through, Limit: limit, Offset: offset}
	list, total, err := s.ChatAreas.List(ctx, area.ID, filter)
	areaResponse(c, map[string]any{"list": list, "total": total}, err)
}

func (s *Service) GetAreaInteraction(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	id, err := uuid.Parse(c.Param("interactionID"))
	if err != nil {
		areaBadRequest(c, "无效的交互 ID")
		return
	}
	out, err := s.ChatAreas.Detail(ctx, area.ID, id.String())
	areaResponse(c, out, err)
}

func (s *Service) GetAreaArchive(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	limit, offset, ok := areaPage(c)
	if !ok {
		return
	}
	list, total, err := s.ChatAreas.Legacy(ctx, area.ID, string(c.Query("role")), limit, offset)
	areaResponse(c, dto.ChatRecordListResp{Total: total, List: dto.RawChatRecordList2Resp(list)}, err)
}

func (s *Service) ForgetAreaEvidence(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("recordID"), 10, 64)
	if err != nil || id <= 0 {
		areaBadRequest(c, "无效的证据 ID")
		return
	}
	ev, err := s.DAO.ChatRecord.GetByID(ctx, id)
	if err != nil {
		areaResponse(c, nil, err)
		return
	}
	if ev.ChatAreaID != area.ID {
		areaResponse(c, nil, gorm.ErrRecordNotFound)
		return
	}
	s.forgetEvidence(ctx, c, id)
}

func (s *Service) forgetEvidence(ctx context.Context, c *app.RequestContext, id int64) {
	if s.DAO == nil || s.DAO.ChatRecord == nil {
		areaResponse(c, nil, errors.New("evidence DAO unavailable"))
		return
	}
	reason := chatarea.CleanText(string(c.Query("reason")), 300)
	var revoked int64
	var err error
	if s.MemoryV2 != nil && s.MemoryV2.Service != nil {
		revoked, err = s.MemoryV2.Service.ForgetEvidence(ctx, id, 0, reason)
	} else {
		revoked, err = memoryv2.ForgetEvidence(ctx, s.DAO.DB, id, 0, reason)
	}
	areaResponse(c, map[string]any{"revoked_sources": revoked}, err)
}

// ListAreaEvidence 返回当前区域的全部原文证据。
func (s *Service) ListAreaEvidence(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	limit, offset, ok := areaPage(c)
	if !ok {
		return
	}
	from, ok := areaTime(c, "from")
	if !ok {
		return
	}
	through, ok := areaTime(c, "through")
	if !ok {
		return
	}
	if !from.IsZero() && !through.IsZero() && !from.Before(through) {
		areaBadRequest(c, "from 须早于 through")
		return
	}
	source, status := string(c.Query("source")), string(c.Query("status"))
	switch source {
	case "", "user", "agent", "plugin", "groupmgr", "legacy":
	default:
		areaBadRequest(c, "无效证据来源")
		return
	}
	switch status {
	case "", "visible", "revoked":
	default:
		areaBadRequest(c, "无效证据状态")
		return
	}
	rows, total, err := s.ChatAreas.Evidence(ctx, area.ID, audit.EvidenceFilter{Source: source, Status: status, From: from, Through: through, Limit: limit, Offset: offset})
	areaResponse(c, map[string]any{"list": rows, "total": total}, err)
}

// GetAreaEvidence 返回区域限定的单条脱敏证据。
func (s *Service) GetAreaEvidence(ctx context.Context, c *app.RequestContext) {
	area := s.areaRequest(ctx, c)
	if area == nil {
		return
	}
	id, err := strconv.ParseInt(c.Param("recordID"), 10, 64)
	if err != nil || id < 1 {
		areaBadRequest(c, "无效证据 ID")
		return
	}
	view, err := s.ChatAreas.EvidenceByID(ctx, area.ID, id)
	areaResponse(c, view, err)
}
