package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"JuanNiang-Neo/internal/adapter"
	agentprompt "JuanNiang-Neo/internal/agent/prompt"
	"JuanNiang-Neo/internal/chatarea"
	audit "JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/groupactivity"
	"JuanNiang-Neo/internal/memory/modules"
)

func (h *HagoCenter) observeGroupActivity(ctx context.Context, ev adapter.Event) {
	msg := ev.Message
	if h.GroupActivity == nil || ev.PostType != "message" || ev.IsCronJob || ev.Webhook != nil || msg == nil || msg.MessageType != "group" || msg.GroupID <= 0 || msg.UserID <= 0 || msg.UserID == ev.SelfID || msg.SubType == "group_self" {
		return
	}
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypeGroup, msg.GroupID)
	if err != nil {
		return
	}
	at := time.Now()
	if msg.Time > 0 {
		at = time.Unix(msg.Time, 0)
	} else if ev.Time > 0 {
		at = time.Unix(ev.Time, 0)
	}
	if err := h.GroupActivity.Observe(ctx, groupactivity.Group{ID: msg.GroupID, AreaID: area.ID}, msg.MessageID, at, time.Now()); err != nil {
		log.Warn("活跃群聊成员发言更新失败", "err", err, "group", msg.GroupID)
	}
}

func (h *HagoCenter) RunGroupActivity(ctx context.Context, req groupactivity.Request) groupactivity.Result {
	result := groupactivity.Result{Status: "failed"}
	if h == nil || h.EinoAgent == nil || h.Adapter == nil || h.Prompt == nil || h.Session == nil || h.ChatAreas == nil {
		result.Error = "Agent 尚未就绪"
		return result
	}
	if req.Guard == nil || req.Guard(ctx) != nil {
		result.Status = "canceled"
		result.Error = "主动轮次不再有效"
		return result
	}
	area, err := h.DAO.ChatArea.GetByID(ctx, req.Record.ChatAreaID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	sess, err := h.Session.GetOrCreate(ctx, area.ID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	system, err := h.Prompt.BuildSystemPrompt(ctx)
	if err != nil || system == "" {
		system = agentprompt.SystemLockedPromptContent
	}
	query := "群聊主动活跃：根据当前群内近期可见上下文，自然地接续话题；最多发一句简短文字或一个已有表情，不要说明这是定时任务，也不要机械询问为什么没人说话。"
	parts := []string{system, fmt.Sprintf("【当前聊天环境】群聊，群号 %d，群名 %s。当前没有发言用户，不得推断或冒充任何成员或管理员。", req.Record.GroupID, req.Record.GroupName), "【主动活跃任务】仅可向当前群发送最多一条消息；可以使用常规已授权查询工具，但所有发送只能到当前群。若当前没有合适的自然内容，输出 __NO_REPLY__。", req.ExtraPrompt, memoryContextMarker}
	instruction := joinPromptParts(parts...)
	msg := &adapter.MessageEvent{MessageType: "group", GroupID: req.Record.GroupID}
	loopID := ""
	if h.Loops != nil {
		loopID = h.Loops.Register(&AgentLoop{ChatAreaID: area.ID, MessageType: "group", TargetID: req.Record.GroupID, UserID: 0, UserMsg: "群聊主动活跃", Entry: "group_activity"})
		defer h.Loops.Unregister(loopID)
	}
	id := req.Record.InteractionID
	if id == "" {
		id = req.Record.ID
	}
	row := audit.Interaction{ChatAreaID: area.ID, ID: id, Kind: audit.Agent, Status: "running", Entry: "group_activity", StartedAt: time.Now()}
	auditCtx, auditCancel := chatarea.AuditContext(ctx)
	defer auditCancel()
	inserted, err := h.ChatAreas.Begin(auditCtx, row)
	if err != nil {
		result.Error = "创建主动轮次审计失败"
		return result
	}
	if !inserted {
		result.Status = "unknown"
		result.Error = "轮次审计 ID 冲突"
		return result
	}
	run := &agentInteraction{row: row, usage: map[string]int64{}, tools: map[string]audit.Event{}, clock: h.ChatAreas.Day}
	h.auditEvent(ctx, row, audit.Event{Key: "activity-trigger", Kind: "trigger", Status: "started", Name: "group_activity", Result: "连续沉默后主动活跃群聊"})
	result = h.executeAgent(ctx, agentExecution{msg: msg, area: area, session: sess, settings: h.getReplySettings(ctx), instruction: instruction, sessionContext: "", query: query, loopID: loopID, messages: []*schema.Message{{Role: schema.User, Content: "[SYSTEM TRIGGER] " + query}}, audit: run, admins: nil, activity: &req})
	return result
}

func (h *HagoCenter) IsChatAreaBusy(areaID string) bool {
	if h == nil {
		return true
	}
	h.batchMu.Lock()
	for key, b := range h.batches {
		if b != nil && key == areaID {
			h.batchMu.Unlock()
			return true
		}
	}
	h.batchMu.Unlock()
	if h.Concurrency != nil && h.Concurrency.ActiveCount(areaID) > 0 {
		return true
	}
	if h.Loops != nil {
		for _, loop := range h.Loops.List() {
			if loop.ChatAreaID == areaID && loop.Entry != "group_activity" {
				return true
			}
		}
	}
	return false
}

func (h *HagoCenter) RecordGroupAction(ctx context.Context, action groupactivity.Action) {
	if h.GroupActivity == nil {
		return
	}
	ctx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypeGroup, action.GroupID)
	if err != nil {
		log.Warn("群管理操作区域解析失败", "err", err)
		return
	}
	action.ChatAreaID = area.ID

	if err := h.GroupActivity.RecordAction(ctx, action); err != nil {
		log.Warn("群管理回执持久化失败", "err", err, "action", action.ID)
	}
}

func (h *HagoCenter) recordActivityReply(ctx context.Context, run groupactivity.Record, content string, messageID int64, interactionID string) *models.ChatRecord {
	ctx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	clean := chatarea.CleanText(chatarea.MessageText(parseCQToSegments(content)), 2000)
	if clean == "" || chatarea.SensitiveText(clean) {
		return nil
	}
	ref := fmt.Sprintf("activity:%s:%s", run.ID, run.Cycle)
	record, err := h.Session.AppendRecordWithSource(ctx, run.ChatAreaID, 0, "assistant", clean, 0, nil, models.ChatSourceAgent, ref, models.JSONMap{"activity_record_id": run.ID, "allow_extract": false, "interaction_id": interactionID, "onebot_message_id": messageID})
	if err != nil {
		log.Error("主动发言审计证据写入失败", "record", run.ID, "err", err)
		return nil
	}
	if h.memoryV2Observe(run.ChatAreaID) {
		var id *int64
		if record != nil {
			id = &record.ID
		}
		if err := h.MemoryV2.Service.ObserveTurn(ctx, modules.ObserveTurnRequest{ChatAreaID: run.ChatAreaID, ChatRecordID: id, AllowFormation: false, Message: modules.WorkingMessage{Role: "assistant", Source: models.ChatSourceAgent, SourceRef: ref, MessageID: fmt.Sprint(messageID), Content: clean, CreatedAt: time.Now(), Metadata: modules.JSONMap{"group_activity": true, "allow_extract": false, "activity_record_id": run.ID}}}); err != nil {
			log.Warn("主动发言工作记忆写入失败，原文证据已保留", "record", run.ID, "err", err)
		}
	}
	return record
}

func (h *HagoCenter) prepareManagementAction(ctx context.Context, sc *MsgSessionCtx, toolName, argsJSON, callID string) *groupactivity.Action {
	var args struct {
		GroupID   int64 `json:"group_id"`
		UserID    int64 `json:"user_id"`
		MessageID int64 `json:"message_id"`
		Duration  int   `json:"duration"`
		Enable    bool  `json:"enable"`
	}
	if json.Unmarshal([]byte(argsJSON), &args) != nil {
		return nil
	}
	// 撤回只有消息 ID，必须在实际执行前确认其目标，不能借用触发群。
	if toolName == "delete_msg" {
		target, err := h.Adapter.GetMsg(args.MessageID)
		if err != nil || target == nil || target.MessageType != "group" {
			return nil
		}
		args.GroupID, args.UserID = target.GroupID, target.UserID
	}
	if args.GroupID <= 0 {
		return nil
	}
	kind, summary := "", ""
	switch toolName {
	case "delete_msg":
		kind = "recall"
		summary = fmt.Sprintf("撤回消息 %d", args.MessageID)
	case "ban_group_member":
		if args.Duration == 0 {
			kind = "unmute"
			summary = fmt.Sprintf("解除成员 %d 禁言", args.UserID)
		} else {
			kind = "mute"
			summary = fmt.Sprintf("禁言成员 %d %d 秒", args.UserID, args.Duration)
		}
	case "kick_group_member":
		kind = "kick"
		summary = fmt.Sprintf("移出成员 %d", args.UserID)
	case "set_group_whole_ban":
		kind = "whole_ban"
		if args.Enable {
			summary = "开启全员禁言"
		} else {
			summary = "关闭全员禁言"
		}
	case "set_group_card":
		kind = "card"
		summary = fmt.Sprintf("修改成员 %d 群名片", args.UserID)
	default:
		return nil
	}
	if sc != nil && sc.Activity != nil && sc.Activity.Record.GroupID != args.GroupID {
		return nil
	}
	interaction := callID
	if sc != nil && sc.Audit != nil {
		interaction = sc.Audit.row.ID
	}
	operationID := uuid.NewString()
	if callID != "" {
		operationID = uuid.NewSHA1(uuid.NameSpaceOID, []byte("management:"+interaction+":"+callID)).String()
	}
	return &groupactivity.Action{ID: operationID, GroupID: args.GroupID, UserID: args.UserID, MessageID: args.MessageID, Duration: args.Duration, Kind: kind, Source: "agent_tool", ToolCallID: callID, InteractionID: interaction, Summary: summary, Status: "pending"}
}

// ProjectGroupAction 仅重试证据及记忆投影，绝不重新执行 QQ 管理操作。
func (h *HagoCenter) ProjectGroupAction(ctx context.Context, action groupactivity.Action) error {
	if action.Status != "succeeded" {
		return nil
	}
	// 兼容旧回执曾错误绑定的零值 ID，让后台重试自动补齐证据。
	if action.EvidenceID == nil || *action.EvidenceID <= 0 {
		record, err := h.ChatAreas.FindEvidence(ctx, action.ChatAreaID, models.ChatSourceGroupMgr, action.ID, "assistant")
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if record == nil {
			record, err = h.Session.AppendRecordWithSource(ctx, action.ChatAreaID, 0, "assistant", action.Summary, 0, nil, models.ChatSourceGroupMgr, action.ID, models.JSONMap{"management_event": action.Kind != "warning", "allow_extract": false, "management_action_id": action.ID, "kind": action.Kind, "duration": action.Duration, "target_user_id": action.UserID, "message_id": action.MessageID, "interaction_id": action.InteractionID})
			if err != nil {
				return err
			}
			if record == nil {
				record, err = h.ChatAreas.FindEvidence(ctx, action.ChatAreaID, models.ChatSourceGroupMgr, action.ID, "assistant")
				if err != nil {
					return err
				}
			}
		}
		if record == nil || record.ID <= 0 {
			return fmt.Errorf("group management evidence unavailable")
		}
		action.EvidenceID = &record.ID
		if err := h.GroupActivity.AttachActionEvidence(ctx, action.ID, record.ID); err != nil {
			return err
		}
	}
	if h.MemoryV2 == nil {
		return nil
	}
	return h.MemoryV2.Service.ObserveManagement(ctx, modules.ManagementEvent{ID: action.ID, ChatAreaID: action.ChatAreaID, Kind: action.Kind, Content: "群管理操作：" + action.Summary, RecordID: *action.EvidenceID, UserID: action.UserID, Duration: action.Duration, At: action.CreatedAt})
}
