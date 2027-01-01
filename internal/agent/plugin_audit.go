package agent

import (
	"context"
	"strconv"
	"time"

	"JuanNiang-Neo/internal/chatarea"
	audit "JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/pluggin"
)

func pluginAuditRow(execution pluggin.PluginExecutionContext, area string, showTrigger bool) audit.Interaction {
	row := audit.Interaction{
		ChatAreaID: area, ID: execution.AuditRootID, Kind: audit.Plugin, Entry: execution.AuditRootEntry,
		PluginName: chatarea.CleanText(execution.PluginName, 150), PluginVersion: chatarea.CleanText(execution.PluginVersion, 80),
		PluginPPID: chatarea.CleanText(execution.PluginPPID, 150), Status: "running", StartedAt: execution.AuditRootStartedAt,
	}
	if row.ID == "" {
		row.ID, row.Entry, row.StartedAt = execution.ID, execution.Entry, execution.StartedAt
	}
	if showTrigger {
		row.UserID = execution.TriggerUserID
	}
	return row
}

// AuditPluginExecution 记录执行开始和结束，独立于 Memory V2 策略。
func (h *HagoCenter) AuditPluginExecution(execution pluggin.PluginExecutionContext, trigger *pluggin.EventData) {
	if h.ChatAreas == nil || execution.ID == "" {
		return
	}
	ctx, cancel := chatarea.AuditContext(context.Background())
	defer cancel()
	row := pluginAuditRow(execution, execution.TriggerChatAreaID, true)
	if execution.ID == row.ID {
		chatarea.ReportFailure("plugin_execution", h.ChatAreas.RecordPluginRun(ctx, audit.PluginRun{
			ID: row.ID, Status: execution.Status, FinishedAt: execution.FinishedAt,
		}))
	}
	if row.ChatAreaID == "" {
		return
	}
	_, err := h.ChatAreas.Begin(ctx, row)
	chatarea.ReportFailure("plugin_begin", err)
	if trigger != nil && trigger.PostType == "message" && execution.ID == row.ID {
		ref := messageIDString(execution.TriggerMessageID)
		if ref == "" {
			ref = execution.ID
		}
		text := safeAgentEvidence(trigger.RawMessage)
		var record *models.ChatRecord
		if text != "" {
			record = h.auditEvidence(ctx, row.ChatAreaID, execution.TriggerUserID, models.ChatSourceUser, ref, "user", text)
		}
		h.auditEvent(ctx, row, audit.Event{
			Key: "input:" + execution.ID, Kind: "input", MessageID: execution.TriggerMessageID, RecordID: evidenceID(record),
		})
	}
	h.auditEvent(ctx, row, audit.Event{
		Key: "execution:" + execution.ID + ":" + execution.Status, Kind: "execution", Name: execution.Entry,
		Status: execution.Status, ExecutionID: execution.ID, ParentExecutionID: execution.ParentExecutionID,
	})
}

// AuditPluginOutput 建立目的会话正文与来源会话回执两个投影。
func (h *HagoCenter) AuditPluginOutput(output pluggin.OutboundEvent, content string) {
	execution := output.Execution
	if h.ChatAreas == nil || execution.ID == "" || output.TargetID <= 0 ||
		(output.MessageType != "private" && output.MessageType != "group") {
		return
	}
	ctx, cancel := chatarea.AuditContext(context.Background())
	defer cancel()
	origin := execution.TriggerChatAreaID
	target, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaType(output.MessageType), output.TargetID)
	if err != nil {
		chatarea.ReportFailure("plugin_target", err)
		return
	}
	receiptID := output.ReceiptID
	if output.MessageID != 0 {
		receiptID = strconv.FormatInt(output.MessageID, 10)
	}
	event := audit.Event{
		Key: "delivery:" + target.ID + ":" + receiptID, Kind: "delivery", Status: output.Status, Name: output.SendKind,
		ExecutionID: execution.ID, ParentExecutionID: execution.ParentExecutionID,
		TargetID: output.TargetID, TargetType: output.MessageType, MessageID: output.MessageID,
		CreatedAt: time.Now(),
	}
	if output.Time != 0 {
		event.CreatedAt = time.Unix(output.Time, 0)
	}
	if origin != "" && (origin != target.ID || output.Status != "sent") {
		row := pluginAuditRow(execution, origin, true)
		_, err := h.ChatAreas.Begin(ctx, row)
		chatarea.ReportFailure("plugin_origin", err)
		h.auditEvent(ctx, row, event)
	}
	if output.Status != "sent" && origin != "" {
		return
	}
	row := pluginAuditRow(execution, target.ID, origin == target.ID)
	_, err = h.ChatAreas.Begin(ctx, row)
	chatarea.ReportFailure("plugin_delivery", err)
	if output.Status == "sent" {
		h.ChatAreas.RequestSnapshot(*target)
		text := chatarea.CleanText(content, 2000)
		if text == "" {
			event.MetadataOnly = true
		} else {
			ref := execution.ID
			if receiptID != "" {
				ref += ":" + receiptID
			}
			record, lookupErr := h.ChatAreas.FindEvidence(ctx, target.ID, models.ChatSourcePlugin, ref, "assistant")
			if lookupErr != nil || output.Memory == pluggin.PluginMemoryNone {
				var userID int64
				if origin == target.ID {
					userID = execution.TriggerUserID
				}
				record = h.auditEvidence(ctx, target.ID, userID, models.ChatSourceAudit, row.ID+":"+event.Key, "assistant", text)
			}
			event.RecordID = evidenceID(record)
		}
	}
	h.auditEvent(ctx, row, event)
}
