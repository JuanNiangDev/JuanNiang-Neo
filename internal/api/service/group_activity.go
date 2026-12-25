package service

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strconv"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/google/uuid"

	"JuanNiang-Neo/internal/api/dto"
	"JuanNiang-Neo/internal/groupactivity"
)

func (s *Service) activityUnavailable(c *app.RequestContext) bool {
	if s.GroupActivity != nil {
		return false
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.ServerInternalErr, dto.ErrorDetail{ErrorDetail: "活跃群聊服务未初始化"}))
	return true
}
func (s *Service) GetGroupActivityConfig(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	v, e := s.GroupActivity.Config(ctx)
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, v))
}
func (s *Service) UpdateGroupActivityConfig(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	var v groupactivity.Config
	if e := c.BindJSON(&v); e != nil {
		areaBadRequest(c, "invalid group activity config")
		return
	}
	if e := s.GroupActivity.SaveConfig(ctx, v); e != nil {
		areaBadRequest(c, e.Error())
		return
	}
	v, e := s.GroupActivity.Config(ctx)
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, v))
}
func (s *Service) GetGroupActivityGroups(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	v, e := s.GroupActivity.States(ctx)
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, v))
}
func (s *Service) ListGroupActivityRecords(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	group, err := optionalID(c, "group_id")
	if err != nil {
		areaBadRequest(c, err.Error())
		return
	}
	limit, _ := strconv.Atoi(string(c.Query("limit")))
	offset, _ := strconv.Atoi(string(c.Query("offset")))
	from, err := activityTime(c, "from")
	if err != nil {
		areaBadRequest(c, err.Error())
		return
	}
	through, err := activityTime(c, "through")
	if err != nil {
		areaBadRequest(c, err.Error())
		return
	}
	if !from.IsZero() && !through.IsZero() && !through.After(from) {
		areaBadRequest(c, "invalid time range")
		return
	}
	status := string(c.Query("status"))
	if status != "" && !slices.Contains([]string{"running", "sent", "silent", "canceled", "failed", "unknown"}, status) {
		areaBadRequest(c, "invalid activity status")
		return
	}
	v, n, e := s.GroupActivity.Records(ctx, groupactivity.Filter{GroupID: group, Status: status, From: from, Through: through, Limit: limit, Offset: offset})
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, map[string]any{"total": n, "list": v}))
}
func (s *Service) GetGroupActivityRecord(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	if _, err := uuid.Parse(c.Param("id")); err != nil {
		areaBadRequest(c, "invalid record id")
		return
	}
	v, e := s.GroupActivity.Record(ctx, c.Param("id"))
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	var detail any
	if v.InteractionID != "" && s.ChatAreas != nil {
		projection, err := s.ChatAreas.Detail(ctx, v.ChatAreaID, v.InteractionID)
		if err != nil && !(v.Status == "running" && errors.Is(err, gorm.ErrRecordNotFound)) {
			areaResponse(c, nil, err)
			return
		}
		if err == nil {
			detail = projection
		}
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, struct {
		groupactivity.Record
		Audit any `json:"audit,omitempty"`
	}{v, detail}))
}
func (s *Service) ListGroupManagementActions(ctx context.Context, c *app.RequestContext) {
	if s.activityUnavailable(c) {
		return
	}
	group, err := optionalID(c, "group_id")
	if err != nil {
		areaBadRequest(c, err.Error())
		return
	}
	user, err := optionalID(c, "user_id")
	if err != nil {
		areaBadRequest(c, err.Error())
		return
	}
	v, e := s.GroupActivity.Actions(ctx, group, user)
	if e != nil {
		areaResponse(c, nil, e)
		return
	}
	c.JSON(consts.StatusOK, dto.GenFinalResponse(dto.OK, v))
}

func optionalID(c *app.RequestContext, key string) (int64, error) {
	raw := string(c.Query(key))
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return id, nil
}
func activityTime(c *app.RequestContext, key string) (time.Time, error) {
	raw := string(c.Query(key))
	if raw == "" {
		return time.Time{}, nil
	}
	v, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid %s: expected RFC3339", key)
	}
	return v, nil
}
