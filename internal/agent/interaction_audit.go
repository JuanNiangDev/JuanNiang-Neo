package agent

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/chatarea"
	audit "JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/metrics"

	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (h *HagoCenter) observeAreaMessage(ev adapter.Event) {
	msg := ev.Message
	if h.ChatAreas == nil || ev.PostType != "message" || ev.IsCronJob || ev.Webhook != nil ||
		msg == nil || msg.UserID <= 0 || msg.UserID == ev.SelfID || msg.SubType == "group_self" {
		return
	}
	target := getTargetID(msg)
	if target <= 0 {
		return
	}
	name := msg.Sender.Card
	if name == "" {
		name = msg.Sender.Nickname
	}
	now := time.Now()
	at := now
	if msg.Time > 0 {
		at = time.Unix(msg.Time, 0)
	} else if ev.Time > 0 {
		at = time.Unix(ev.Time, 0)
	}
	raw := msg.RawMessage
	if raw == "" {
		raw = chatarea.MessageText(msg.Message)
	}
	h.ChatAreas.ObserveMessage(audit.Message{
		AreaType: models.AreaType(msg.MessageType), TargetID: target, UserID: msg.UserID, MessageID: msg.MessageID,
		Name: chatarea.CleanText(name, 120), Text: raw, At: at, ReceivedAt: now,
	})
}

type agentInteraction struct {
	row       audit.Interaction
	mu        sync.Mutex
	usage     map[string]int64
	tools     map[string]audit.Event
	toolOrder []string
	seq       int
	clock     func(time.Time) string
}

type agentInteractionKey struct{}

func interactionID(area string, userID int64, events []adapter.Event) string {
	var key strings.Builder
	key.WriteString(area + ":" + strconv.FormatInt(userID, 10))
	for _, event := range events {
		if event.Message.MessageID == 0 {
			return uuid.NewString()
		}
		key.WriteString(":" + strconv.FormatInt(event.Message.MessageID, 10))
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(key.String())).String()
}

func (h *HagoCenter) beginAgentInteraction(ctx context.Context, area string, userID int64, events []adapter.Event) (*agentInteraction, bool) {
	if h.ChatAreas == nil {
		return nil, true
	}
	run := &agentInteraction{
		row:   audit.Interaction{ChatAreaID: area, ID: interactionID(area, userID, events), UserID: userID, Kind: audit.Agent, Status: "running", Entry: "react", StartedAt: time.Now()},
		usage: make(map[string]int64), tools: make(map[string]audit.Event), clock: h.ChatAreas.Day,
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	inserted, err := h.ChatAreas.Begin(auditCtx, run.row)
	chatarea.ReportFailure("agent_begin", err)
	return run, inserted || err != nil
}

func (h *HagoCenter) auditEvent(ctx context.Context, row audit.Interaction, event audit.Event) {
	event.ChatAreaID, event.InteractionID = row.ChatAreaID, row.ID
	chatarea.ReportFailure("audit_event", h.ChatAreas.AddEvent(ctx, event))
}

// safeAgentEvidence 保留可回查原文与历史反馈的文本哈希，敏感消息只保留记录身份。
func safeAgentEvidence(text string) string {
	if chatarea.SensitiveText(text) {
		return ""
	}
	return strings.TrimSpace(text)
}

func auditableToolCalls(msg *adapter.MessageEvent, calls []schema.ToolCall) []schema.ToolCall {
	safe := slices.Clone(calls)
	for i := range safe {
		args, _ := toolAuditText(msg, safe[i].Function.Name, safe[i].Function.Arguments, "")
		safe[i].Function.Arguments = args
	}
	return safe
}

func evidenceID(record *models.ChatRecord) *int64 {
	if record == nil {
		return nil
	}
	return &record.ID
}

func (h *HagoCenter) auditEvidence(ctx context.Context, area string, user int64, source, ref, role, content string) *models.ChatRecord {
	if ref != "" {
		record, err := h.ChatAreas.FindEvidence(ctx, area, source, ref, role)
		if err == nil {
			return record
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			chatarea.ReportFailure("evidence_lookup", err)
			return nil
		}
	}
	record, err := h.Session.AppendRecordWithSource(ctx, area, user, role, content, 0, nil, source, ref, nil)
	chatarea.ReportFailure("evidence_write", err)
	if record == nil && err == nil && ref != "" {
		record, err = h.ChatAreas.FindEvidence(ctx, area, source, ref, role)
		chatarea.ReportFailure("evidence_lookup", err)
	}
	return record
}

func (h *HagoCenter) auditAgentInput(ctx context.Context, run *agentInteraction, msg *adapter.MessageEvent, record *models.ChatRecord, index int) *models.ChatRecord {
	if run == nil {
		return record
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	if record == nil && msg.MessageID != 0 {
		found, err := h.ChatAreas.FindEvidence(auditCtx, run.row.ChatAreaID, models.ChatSourceUser, messageIDString(msg.MessageID), "user")
		if err == nil {
			record = found
		}
	}
	h.auditEvent(auditCtx, run.row, audit.Event{
		Key: "input:" + strconv.Itoa(index), Kind: "input", MessageID: msg.MessageID, RecordID: evidenceID(record),
	})
	return record
}

func observeAgentUsage(ctx context.Context, count int) {
	run, _ := ctx.Value(agentInteractionKey{}).(*agentInteraction)
	if run == nil || count <= 0 {
		return
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	run.usage[run.clock(time.Now())] += int64(count)
}

func (h *HagoCenter) bookAgentUsage(ctx context.Context, run *agentInteraction, sessionID string) int64 {
	if run == nil {
		return 0
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	var count int64
	for _, tokens := range run.usage {
		count += tokens
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	chatarea.ReportFailure("agent_tokens", h.ChatAreas.RecordTokens(auditCtx, run.row, sessionID, run.usage))
	if count > 0 {
		metrics.LLMTokensTotal.WithLabelValues("agent").Add(float64(count))
	}
	return count
}

func (r *agentInteraction) captureTool(callID, name, args, status, result string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if callID == "" {
		r.seq++
		callID = strconv.Itoa(r.seq)
	}
	if _, exists := r.tools[callID]; !exists {
		r.toolOrder = append(r.toolOrder, callID)
	}
	r.tools[callID] = audit.Event{Key: "tool:" + callID, Kind: "tool", Name: name, CallID: callID, Arguments: args, Status: status, Result: result, CreatedAt: time.Now()}
}

func (h *HagoCenter) saveAgentTools(ctx context.Context, run *agentInteraction, calls []schema.ToolCall, outcome string) {
	if run == nil {
		return
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	written := make(map[string]bool)
	for _, call := range calls {
		if call.ID == "" || written[call.ID] {
			continue
		}
		written[call.ID] = true
		event, exists := run.tools[call.ID]
		if !exists {
			status := "not_executed"
			if outcome == "timeout" {
				status = outcome
			}
			event = audit.Event{Key: "tool:" + call.ID, Kind: "tool", Name: call.Function.Name, CallID: call.ID, Status: status}
		}
		h.auditEvent(auditCtx, run.row, event)
	}
	for _, id := range run.toolOrder {
		if !written[id] {
			h.auditEvent(auditCtx, run.row, run.tools[id])
		}
	}
}

type deliveryReceipt struct {
	TargetType                    string
	TargetID, MessageID           int64
	CallID, Content, Status, Name string
}

func (h *HagoCenter) auditAgentDelivery(ctx context.Context, run *agentInteraction, receipt deliveryReceipt, record *models.ChatRecord, index int) {
	if run == nil {
		return
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	h.auditEvent(auditCtx, run.row, audit.Event{
		Key: "delivery:" + strconv.Itoa(index), Kind: "delivery", Name: receipt.Name, CallID: receipt.CallID,
		Status: receipt.Status, TargetType: receipt.TargetType, TargetID: receipt.TargetID, MessageID: receipt.MessageID, RecordID: evidenceID(record),
	})
}

// projectRemoteAgentDelivery 仅在实际收件区域建立正文投影。
func (h *HagoCenter) projectRemoteAgentDelivery(ctx context.Context, run *agentInteraction, receipt deliveryReceipt, index int) {
	if run == nil || receipt.Status != "sent" {
		return
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	target, err := h.DAO.ChatArea.GetOrCreate(auditCtx, models.AreaType(receipt.TargetType), receipt.TargetID)
	if err != nil {
		chatarea.ReportFailure("agent_delivery_target", err)
		return
	}
	h.ChatAreas.RequestSnapshot(*target)
	now := time.Now()
	row := run.row
	row.ChatAreaID, row.Entry, row.UserID, row.Status, row.FinishedAt = target.ID, "tool_delivery", 0, "completed", &now
	_, err = h.ChatAreas.Begin(auditCtx, row)
	if err != nil {
		chatarea.ReportFailure("agent_delivery_target", err)
		return
	}
	key := "delivery:" + strconv.Itoa(index)
	var record *models.ChatRecord
	content := chatarea.CleanText(receipt.Content, 2000)
	if content != "" {
		record = h.auditEvidence(auditCtx, target.ID, 0, models.ChatSourceAudit, row.ID+":"+key, "assistant", content)
	}
	h.auditEvent(auditCtx, row, audit.Event{
		Key: key, Kind: "delivery", Name: receipt.Name, CallID: receipt.CallID,
		Status: receipt.Status, TargetType: receipt.TargetType, TargetID: receipt.TargetID, MessageID: receipt.MessageID,
		RecordID: evidenceID(record), MetadataOnly: record == nil,
	})
}

func (h *HagoCenter) finishAgentAudit(ctx context.Context, run *agentInteraction, status string) {
	if run == nil {
		return
	}
	auditCtx, cancel := chatarea.AuditContext(ctx)
	defer cancel()
	row := run.row
	now := time.Now()
	row.Status, row.FinishedAt = status, &now
	chatarea.ReportFailure("agent_finish", h.ChatAreas.Finish(auditCtx, row))
}

func interactionStatus(outcome string, denied, blocked bool, receipts []deliveryReceipt) string {
	switch {
	case outcome == "timeout":
		return "timeout"
	case outcome == "error":
		return "failed"
	case denied:
		return "denied"
	case blocked:
		return "blocked"
	}
	var sent, failed, unknown, canceled int
	for _, receipt := range receipts {
		switch receipt.Status {
		case "sent":
			sent++
		case "failed":
			failed++
		case "unknown":
			unknown++
		case "canceled":
			canceled++
		}
	}
	switch {
	case sent > 0 && (failed > 0 || unknown > 0 || canceled > 0):
		return "partial"
	case sent > 0:
		return "completed"
	case unknown > 0:
		return "unknown"
	case canceled > 0:
		return "canceled"
	case failed > 0:
		return "delivery_failed"
	default:
		return "silent"
	}
}
