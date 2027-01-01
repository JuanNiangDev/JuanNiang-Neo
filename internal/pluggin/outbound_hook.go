package pluggin

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/metrics"

	"github.com/google/uuid"
	lua "github.com/yuin/gopher-lua"
)

// OutboundEvent 描述插件通过 OneBot11 发出的出站消息（普通消息/表情/合并转发/命令回复）。
type OutboundEvent struct {
	SourcePlugin string
	MessageType  string // "group" | "private"
	TargetID     int64  // group_id 或 user_id
	SendKind     string // "msg" | "forward" | "sticker"
	MessageID    int64
	Time         int64
	Msg          any
	Nodes        []adapter.ForwardNode
	Execution    PluginExecutionContext
	Memory       string
	AllowExtract bool
	ReceiptID    string
	Status       string
}

// emitOutboundAsync 异步将插件出站消息派发给订阅 on_outbound_message 的其它插件。
// 在独立 goroutine 中执行，绝不阻塞发送方插件或其 stateMu 锁。
func (pe *PluginEngine) emitOutboundAsync(ev OutboundEvent) {
	if ev.SourcePlugin == "" {
		return
	}
	if ev.Time == 0 {
		ev.Time = time.Now().Unix()
	}
	if ev.ReceiptID == "" {
		ev.ReceiptID = uuid.NewString()
	}
	ev.Status = "sent"
	go func() {
		content := safePluginOutputSummary(ev)
		if pe.memorySink != nil && ev.Memory != PluginMemoryNone && content != "" {
			_ = pe.memorySink.RecordOutput(context.Background(), PluginOutput{
				Execution: ev.Execution, MessageType: ev.MessageType, TargetID: ev.TargetID,
				MessageID: ev.MessageID, ReceiptID: ev.ReceiptID, SendKind: ev.SendKind, Content: content,
				Memory: ev.Memory, AllowExtract: ev.AllowExtract,
			})
		}
		if pe.auditSink != nil {
			pe.activateAudit(ev.Execution)
			pe.auditSink.AuditPluginOutput(ev, content)
		}
		pe.dispatchOutboundMessage(ev)
	}()
}

func (pe *PluginEngine) auditFailedSend(execution PluginExecutionContext, messageType string, targetID int64, kind string) {
	if pe.auditSink != nil {
		pe.activateAudit(execution)
		pe.auditSink.AuditPluginOutput(OutboundEvent{
			Execution: execution, MessageType: messageType, TargetID: targetID,
			SendKind: kind, ReceiptID: uuid.NewString(), Status: "failed", Time: time.Now().Unix(),
		}, "")
	}
	pe.finishDirectSendExecution(execution, "failed")
}

func outboundCurrentEvent(ev OutboundEvent) EventData {
	out := EventData{
		PostType:    "outbound",
		MessageType: ev.MessageType,
	}
	if ev.MessageType == "group" {
		out.GroupID = ev.TargetID
	} else {
		out.UserID = ev.TargetID
	}
	return out
}

func (pe *PluginEngine) dispatchOutboundMessage(ev OutboundEvent) {
	for _, p := range pe.snapshot() {
		if p.Manifest.Name == ev.SourcePlugin {
			// 自发送隔离：避免源插件收到自己的出站事件导致递归
			continue
		}
		if !p.HasPermission("onebot11") {
			continue
		}
		p.stateMu.Lock()
		if p.closed {
			p.stateMu.Unlock()
			continue
		}
		fn := p.State.GetGlobal("on_outbound_message")
		if fn.Type() != lua.LTFunction {
			p.stateMu.Unlock()
			continue
		}
		prevEv, prevExecution := p.currentEv, p.currentExecution
		p.currentEv = outboundCurrentEvent(ev)
		p.currentExecution = ev.Execution
		execution := pe.beginExecutionWithParent(p, p.currentEv, "on_outbound_message", ev.Execution.ID)
		p.currentExecution = execution
		table := outboundEventToLua(p.State, ev)
		p.State.Push(fn)
		p.State.Push(table)
		start := time.Now()
		status := "completed"
		if err := p.State.PCall(1, 0, nil); err != nil {
			status = "failed"
			log.Error("插件 on_outbound_message 错误", "plugin", p.Manifest.Name, "source_plugin", ev.SourcePlugin, "err", err)
			metrics.PluginHookErrorsTotal.WithLabelValues(filepath.Base(p.Dir), "on_outbound_message").Inc()
		} else {
			metrics.PluginHookDuration.WithLabelValues(filepath.Base(p.Dir), "on_outbound_message").Observe(time.Since(start).Seconds())
		}
		p.currentEv, p.currentExecution = prevEv, prevExecution
		p.stateMu.Unlock()
		pe.finishExecution(execution, status)
	}
}

func segmentsToLua(L *lua.LState, segs []adapter.Segment) (*lua.LTable, string, string) {
	arr := L.NewTable()
	var textParts []string
	replyTo := ""
	for i, seg := range segs {
		st := L.NewTable()
		L.SetField(st, "type", lua.LString(seg.Type))
		L.SetField(st, "data", goToLuaValue(L, seg.Data))
		L.SetTable(arr, lua.LNumber(i+1), st)

		switch seg.Type {
		case "text":
			if txt, ok := seg.Data["text"].(string); ok && txt != "" {
				textParts = append(textParts, txt)
			}
		case "reply":
			if replyTo == "" {
				if id, ok := seg.Data["id"]; ok {
					replyTo = fmt.Sprint(id)
				}
			}
		case "image":
			if f, ok := seg.Data["file"].(string); ok && f != "" {
				textParts = append(textParts, fmt.Sprintf("[CQ:image,file=%s]", f))
			} else {
				textParts = append(textParts, "[图片]")
			}
		}
	}
	return arr, strings.Join(textParts, ""), replyTo
}

func forwardNodesToLua(L *lua.LState, nodes []adapter.ForwardNode) (*lua.LTable, string) {
	arr := L.NewTable()
	var textParts []string
	for i, n := range nodes {
		nt := L.NewTable()
		if n.ID != 0 {
			L.SetField(nt, "id", lua.LString(strconv.FormatInt(n.ID, 10)))
		}
		if n.Uin != 0 {
			L.SetField(nt, "user_id", lua.LNumber(n.Uin))
		}
		if n.Name != "" {
			L.SetField(nt, "nickname", lua.LString(n.Name))
		}
		switch c := n.Content.(type) {
		case []adapter.Segment:
			segTbl, summary, _ := segmentsToLua(L, c)
			L.SetField(nt, "content", segTbl)
			if summary != "" {
				textParts = append(textParts, summary)
			}
		case string:
			L.SetField(nt, "content", lua.LString(c))
			if c != "" {
				textParts = append(textParts, c)
			}
		default:
			if c != nil {
				s := fmt.Sprint(c)
				L.SetField(nt, "content", lua.LString(s))
				if s != "" {
					textParts = append(textParts, s)
				}
			}
		}
		L.SetTable(arr, lua.LNumber(i+1), nt)
	}
	return arr, strings.Join(textParts, "\n")
}

func outboundEventToLua(L *lua.LState, ev OutboundEvent) *lua.LTable {
	t := L.NewTable()
	L.SetField(t, "post_type", lua.LString("outbound"))
	L.SetField(t, "source_plugin", lua.LString(ev.SourcePlugin))
	L.SetField(t, "message_type", lua.LString(ev.MessageType))
	if ev.MessageType == "group" {
		L.SetField(t, "group_id", lua.LNumber(ev.TargetID))
	} else {
		L.SetField(t, "user_id", lua.LNumber(ev.TargetID))
	}
	L.SetField(t, "send_kind", lua.LString(ev.SendKind))
	L.SetField(t, "time", lua.LNumber(ev.Time))
	if ev.MessageID != 0 {
		L.SetField(t, "message_id", lua.LString(strconv.FormatInt(ev.MessageID, 10)))
	} else {
		L.SetField(t, "message_id", lua.LString("0"))
	}

	replyTo := ""
	rawSummary := ""

	if ev.SendKind == "forward" {
		nodeTbl, summary := forwardNodesToLua(L, ev.Nodes)
		L.SetField(t, "nodes", nodeTbl)
		rawSummary = summary
	} else {
		switch m := ev.Msg.(type) {
		case []adapter.Segment:
			segTbl, summary, r := segmentsToLua(L, m)
			L.SetField(t, "message", segTbl)
			rawSummary = summary
			replyTo = r
		case string:
			if adapter.HasCQCode(m) {
				segs := adapter.ParseCQCodes(m)
				segTbl, _, r := segmentsToLua(L, segs)
				L.SetField(t, "message", segTbl)
				replyTo = r
			} else {
				segTbl := L.NewTable()
				st := L.NewTable()
				L.SetField(st, "type", lua.LString("text"))
				d := L.NewTable()
				L.SetField(d, "text", lua.LString(m))
				L.SetField(st, "data", d)
				L.SetTable(segTbl, lua.LNumber(1), st)
				L.SetField(t, "message", segTbl)
			}
			rawSummary = m
		}
	}

	L.SetField(t, "raw_message", lua.LString(rawSummary))
	L.SetField(t, "is_reply", lua.LBool(replyTo != ""))
	if replyTo != "" {
		L.SetField(t, "reply_to", lua.LString(replyTo))
	}
	return t
}
