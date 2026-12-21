package pluggin

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"JuanNiang-Neo/internal/adapter"

	"github.com/google/uuid"
	lua "github.com/yuin/gopher-lua"
)

const (
	PluginMemoryWorking  = "working"
	PluginMemoryNone     = "none"
	PluginMemoryExplicit = "explicit"
	PluginMemoryExtract  = "extract"
)

// PluginMemoryConfig 是 pluggin.yaml 的记忆策略；零值兼容旧插件。
type PluginMemoryConfig struct {
	Output   string `yaml:"output" json:"output"`
	LongTerm string `yaml:"long_term" json:"long_term"`
}

func (c PluginMemoryConfig) normalized() PluginMemoryConfig {
	if c.Output != PluginMemoryNone {
		c.Output = PluginMemoryWorking
	}
	if c.LongTerm != PluginMemoryExtract {
		c.LongTerm = PluginMemoryExplicit
	}
	return c
}

// PluginExecutionContext 在插件回调、异步任务和发送 goroutine 之间按值传播。
type PluginExecutionContext struct {
	ID                string
	PluginPPID        string
	PluginName        string
	PluginVersion     string
	TriggerChatAreaID string
	TriggerUserID     int64
	TriggerMessageID  int64
	Entry             string
	ParentExecutionID string
	Status            string
	StartedAt         time.Time
	FinishedAt        *time.Time
	// OutputMemory is an execution-local reply override. It is intentionally not
	// persisted as execution metadata; each emitted output still carries its own
	// resolved Memory policy.
	OutputMemory string
}

// PluginOutput 描述一次实际发送成功、经过安全摘要后的插件结果。
type PluginOutput struct {
	Execution    PluginExecutionContext
	MessageType  string
	TargetID     int64
	MessageID    int64
	SendKind     string
	Content      string
	Memory       string
	AllowExtract bool
}

type PluginMemoryProposal struct {
	Execution     PluginExecutionContext
	Kind          string
	Content       string
	DedupeKey     string
	TTL           time.Duration
	SubjectUserID *int64
	Importance    float64
}

// PluginMemorySink 是插件引擎唯一依赖的窄记忆接口。
type PluginMemorySink interface {
	RecordExecution(ctx context.Context, execution PluginExecutionContext) error
	RecordOutput(ctx context.Context, output PluginOutput) error
	ProposeMemory(ctx context.Context, proposal PluginMemoryProposal) error
}

func (pe *PluginEngine) SetMemorySink(sink PluginMemorySink) { pe.memorySink = sink }

func (pe *PluginEngine) beginExecution(p *LoadedPlugin, event EventData, entry string) PluginExecutionContext {
	parentID := ""
	if parent := p.currentExecution; parent.ID != "" && (entry == "async_callback" || entry == "on_outbound_message") {
		parentID = parent.ID
	}
	return pe.beginExecutionWithParent(p, event, entry, parentID)
}

func (pe *PluginEngine) beginExecutionWithParent(p *LoadedPlugin, event EventData, entry, parentID string) PluginExecutionContext {
	now := time.Now()
	exec := PluginExecutionContext{
		ID: uuid.NewString(), PluginPPID: p.Manifest.PPID, PluginName: p.Manifest.Name,
		PluginVersion: p.Manifest.Version, TriggerUserID: event.UserID, TriggerMessageID: event.MessageID,
		Entry: entry, ParentExecutionID: parentID, Status: "running", StartedAt: now,
	}
	if pe.agentOp != nil {
		exec.TriggerChatAreaID = pe.agentOp.GetChatAreaID(event.UserID, event.GroupID, event.MessageType)
	}
	if pe.memorySink != nil {
		_ = pe.memorySink.RecordExecution(context.Background(), exec)
	}
	return exec
}

func (pe *PluginEngine) finishExecution(exec PluginExecutionContext, status string) {
	if exec.ID == "" || pe.memorySink == nil {
		return
	}
	now := time.Now()
	exec.Status = status
	exec.FinishedAt = &now
	_ = pe.memorySink.RecordExecution(context.Background(), exec)
}

func (pe *PluginEngine) executionForSend(L *lua.LState, pluginName string) PluginExecutionContext {
	if p := pluginRef(L); p != nil {
		if p.currentExecution.ID != "" {
			return p.currentExecution
		}
		return pe.beginExecution(p, p.currentEv, "direct_send")
	}
	if p := pe.pluginByName(pluginName); p != nil {
		return pe.beginExecution(p, EventData{}, "direct_send")
	}
	return PluginExecutionContext{ID: uuid.NewString(), PluginName: pluginName, Entry: "direct_send", Status: "running", StartedAt: time.Now()}
}

// finishDirectSendExecution 只结束由发送 API 自己创建的 execution。命令、
// webhook 和异步回调 execution 由各自调用框架统一结束，不能在首条发送后提前完成。
func (pe *PluginEngine) finishDirectSendExecution(execution PluginExecutionContext, status string) {
	if execution.Entry == "direct_send" {
		pe.finishExecution(execution, status)
	}
}

func (pe *PluginEngine) outputPolicy(pluginName, override string) (string, bool) {
	policy := PluginMemoryWorking
	extract := false
	if p := pe.pluginByName(pluginName); p != nil {
		cfg := p.Manifest.Memory.normalized()
		policy, extract = cfg.Output, cfg.LongTerm == PluginMemoryExtract
	}
	if override == PluginMemoryNone || override == PluginMemoryWorking {
		policy = override
	}
	return policy, extract
}

var pluginSensitive = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(password|passwd|token|cookie|authorization|secret|api[_-]?key)\s*[:=]\s*\S+`),
	regexp.MustCompile(`(?i)(验证码|动态码|一次性密码|otp)[：:\s]*[0-9]{4,8}`),
	regexp.MustCompile(`(?i)base64://[A-Za-z0-9+/=]{32,}`),
	regexp.MustCompile(`(?:\d[ -]?){16,19}`),
}

func safePluginOutputSummary(ev OutboundEvent) string {
	if ev.SendKind == "sticker" {
		return "插件发送了一个表情"
	}
	if ev.SendKind == "forward" {
		return "插件发送了一条合并转发消息"
	}
	var parts []string
	switch msg := ev.Msg.(type) {
	case string:
		parts = append(parts, msg)
	case []adapter.Segment:
		for _, seg := range msg {
			switch seg.Type {
			case "text":
				if text, ok := seg.Data["text"].(string); ok {
					parts = append(parts, text)
				}
			case "image":
				parts = append(parts, "[图片]")
			case "face":
				parts = append(parts, "[表情]")
			}
		}
	}
	content := strings.TrimSpace(strings.Join(parts, ""))
	for _, re := range pluginSensitive {
		if re.MatchString(content) {
			return ""
		}
	}
	if len([]rune(content)) > 1000 {
		content = string([]rune(content)[:1000]) + "…"
	}
	return content
}

func (pe *PluginEngine) injectMemory(L *lua.LState, _ string) {
	table := L.NewTable()
	L.SetFuncs(table, map[string]lua.LGFunction{
		"remember": func(L *lua.LState) int {
			data := L.CheckTable(1)
			execution := PluginExecutionContext{}
			if p := pluginRef(L); p != nil {
				execution = p.currentExecution
			}
			if execution.ID == "" || execution.TriggerChatAreaID == "" {
				return pushResult(L, ErrMemoryContextUnavailable)
			}
			proposal := PluginMemoryProposal{
				Execution:  execution,
				Kind:       stringField(data, "kind"),
				Content:    stringField(data, "content"),
				DedupeKey:  stringField(data, "dedupe_key"),
				Importance: numberField(data, "importance"),
			}
			if ttl := numberField(data, "ttl_seconds"); ttl > 0 {
				proposal.TTL = time.Duration(ttl * float64(time.Second))
			}
			if v := data.RawGetString("subject_user_id"); v.Type() == lua.LTNumber {
				uid := int64(v.(lua.LNumber))
				proposal.SubjectUserID = &uid
			}
			err := pe.memorySink.ProposeMemory(context.Background(), proposal)
			return pushResult(L, err)
		},
	})
	L.SetGlobal("memory", table)
}

var ErrMemoryContextUnavailable = errors.New("memory: 当前插件执行没有 ChatArea 上下文")

func stringField(t *lua.LTable, key string) string {
	if v := t.RawGetString(key); v.Type() == lua.LTString {
		return string(v.(lua.LString))
	}
	return ""
}

func numberField(t *lua.LTable, key string) float64 {
	if v := t.RawGetString(key); v.Type() == lua.LTNumber {
		return float64(v.(lua.LNumber))
	}
	return 0
}
