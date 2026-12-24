package agent

import (
	"context"
	"strconv"
	"time"

	"JuanNiang-Neo/internal/chatarea"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
	"JuanNiang-Neo/internal/pluggin"
)

var _ pluggin.PluginMemorySink = (*HagoCenter)(nil)

func (h *HagoCenter) RecordExecution(ctx context.Context, execution pluggin.PluginExecutionContext) error {
	// execution 本身只是审计元数据；cron/direct_send 可能没有触发 ChatArea，
	// 仍应记录。实际输出是否进入记忆由目标 ChatArea 的灰度策略决定。
	if h.MemoryV2 == nil || execution.ID == "" || !h.memoryRollout.enabled {
		return nil
	}
	var userID *int64
	if execution.TriggerUserID != 0 {
		uid := execution.TriggerUserID
		userID = &uid
	}
	return h.MemoryV2.Service.RecordExecution(ctx, modules.PluginExecution{
		ID: execution.ID, PluginPPID: execution.PluginPPID, PluginName: execution.PluginName,
		PluginVersion: execution.PluginVersion, TriggerChatAreaID: execution.TriggerChatAreaID,
		TriggerUserID: userID, TriggerMessageID: messageIDString(execution.TriggerMessageID),
		Entry: execution.Entry, ParentExecutionID: optionalString(execution.ParentExecutionID),
		Status: execution.Status, StartedAt: execution.StartedAt, FinishedAt: execution.FinishedAt,
	})
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func (h *HagoCenter) RecordOutput(ctx context.Context, output pluggin.PluginOutput) error {
	if h.MemoryV2 == nil || h.Session == nil || output.Memory == pluggin.PluginMemoryNone || chatarea.SensitiveText(output.Content) {
		return nil
	}
	output.Content = chatarea.CleanText(output.Content, 2000)
	if output.Content == "" {
		return nil
	}
	areaType := models.AreaTypeGroup
	if output.MessageType == "private" {
		areaType = models.AreaTypePrivate
	}
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, areaType, output.TargetID)
	if err != nil {
		return err
	}
	if !h.memoryV2Observe(area.ID) {
		return nil
	}
	observe, allowExtract, err := h.MemoryV2.Service.ResolvePluginOutputPolicy(
		ctx, area.ID, output.Execution.PluginPPID, output.Memory, output.AllowExtract,
	)
	if err != nil {
		return err
	}
	if !observe {
		return nil
	}
	metadata := models.JSONMap{
		"plugin_name":   output.Execution.PluginName,
		"plugin_ppid":   output.Execution.PluginPPID,
		"send_kind":     output.SendKind,
		"message_id":    output.MessageID,
		"allow_extract": allowExtract,
	}
	sourceRef := output.Execution.ID
	if output.MessageID != 0 {
		sourceRef += ":" + strconv.FormatInt(output.MessageID, 10)
	} else if output.ReceiptID != "" {
		sourceRef += ":" + output.ReceiptID
	}
	userID := output.Execution.TriggerUserID
	if area.ID != output.Execution.TriggerChatAreaID {
		userID = 0
	}
	record, err := h.Session.AppendRecordWithSource(ctx, area.ID, userID, "assistant", output.Content, 0, nil,
		models.ChatSourcePlugin, sourceRef, metadata)
	if err != nil {
		return err
	}
	if record == nil {
		return nil
	}
	recordID := &record.ID
	return h.MemoryV2.Service.ObservePluginOutput(ctx, modules.ObserveTurnRequest{
		ChatAreaID: area.ID, ChatRecordID: recordID, AllowFormation: allowExtract,
		Message: modules.WorkingMessage{
			Role: "assistant", Content: output.Content, Source: models.ChatSourcePlugin,
			SourceRef: output.Execution.ID, Name: output.Execution.PluginName,
			UserID: userID, MessageID: messageIDString(output.MessageID),
			CreatedAt: time.Now(), Metadata: modules.JSONMap(metadata),
		},
	})
}

func (h *HagoCenter) ProposeMemory(ctx context.Context, proposal pluggin.PluginMemoryProposal) error {
	if h.MemoryV2 == nil || !h.memoryV2Observe(proposal.Execution.TriggerChatAreaID) {
		return nil
	}
	kind := modules.MemoryKind(proposal.Kind)
	return h.MemoryV2.Service.ProposePluginMemory(ctx, modules.PluginMemoryProposal{
		ExecutionID: proposal.Execution.ID, ChatAreaID: proposal.Execution.TriggerChatAreaID,
		PluginPPID: proposal.Execution.PluginPPID, Kind: kind, Content: proposal.Content,
		DedupeKey: proposal.DedupeKey, TTL: proposal.TTL, SubjectUserID: proposal.SubjectUserID,
		Importance: proposal.Importance,
	})
}

func messageIDString(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}
