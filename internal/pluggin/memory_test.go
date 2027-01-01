package pluggin

import (
	"context"
	"sync"
	"testing"
	"time"

	"JuanNiang-Neo/internal/adapter"

	lua "github.com/yuin/gopher-lua"
)

type captureMemorySink struct {
	mu         sync.Mutex
	outputs    chan PluginOutput
	executions []PluginExecutionContext
}

func (s *captureMemorySink) RecordExecution(_ context.Context, execution PluginExecutionContext) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.executions = append(s.executions, execution)
	return nil
}

func (s *captureMemorySink) RecordOutput(_ context.Context, output PluginOutput) error {
	s.outputs <- output
	return nil
}

func (s *captureMemorySink) ProposeMemory(context.Context, PluginMemoryProposal) error {
	return nil
}

func TestSafePluginOutputSummaryRejectsSensitiveAndBinary(t *testing.T) {
	if got := safePluginOutputSummary(OutboundEvent{SendKind: "msg", Msg: "验证码：123456"}); got != "" {
		t.Fatalf("验证码不应进入记忆: %q", got)
	}
	if got := safePluginOutputSummary(OutboundEvent{SendKind: "msg", Msg: []adapter.Segment{
		{Type: "text", Data: map[string]any{"text": "今日天气晴"}},
		{Type: "image", Data: map[string]any{"file": "base64://secret"}},
	}}); got != "今日天气晴[图片]" {
		t.Fatalf("图片应只保留安全摘要: %q", got)
	}
	if got := safePluginOutputSummary(OutboundEvent{SendKind: "sticker"}); got != "插件发送了一个表情" {
		t.Fatalf("表情摘要错误: %q", got)
	}
}

func TestPluginMemoryDefaults(t *testing.T) {
	cfg := (PluginMemoryConfig{}).normalized()
	if cfg.Output != PluginMemoryWorking || cfg.LongTerm != PluginMemoryExplicit {
		t.Fatalf("旧插件默认策略错误: %+v", cfg)
	}
	cfg = (PluginMemoryConfig{Output: PluginMemoryNone, LongTerm: PluginMemoryExtract}).normalized()
	if cfg.Output != PluginMemoryNone || cfg.LongTerm != PluginMemoryExtract {
		t.Fatalf("显式策略被错误归一化: %+v", cfg)
	}
}

func TestEmitOutboundMemoryPolicy(t *testing.T) {
	sink := &captureMemorySink{outputs: make(chan PluginOutput, 2)}
	engine := &PluginEngine{memorySink: sink}
	execution := PluginExecutionContext{ID: "exec-1", PluginName: "weather"}

	engine.emitOutboundAsync(OutboundEvent{
		SourcePlugin: "weather", MessageType: "group", TargetID: 1001, MessageID: 88,
		SendKind: "msg", Msg: "今天晴", Execution: execution, Memory: PluginMemoryWorking,
	})
	select {
	case output := <-sink.outputs:
		if output.TargetID != 1001 || output.Execution.ID != "exec-1" || output.Content != "今天晴" {
			t.Fatalf("unexpected output: %+v", output)
		}
	case <-time.After(time.Second):
		t.Fatal("working output was not recorded")
	}

	engine.emitOutboundAsync(OutboundEvent{
		SourcePlugin: "weather", MessageType: "group", TargetID: 2002,
		SendKind: "msg", Msg: "临时验证码 123456", Execution: execution, Memory: PluginMemoryNone,
	})
	select {
	case output := <-sink.outputs:
		t.Fatalf("memory=none must not record output: %+v", output)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestStructuredCommandReplyCarriesMemoryOverride(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	plugin := &LoadedPlugin{
		Manifest: Manifest{PPID: "plugin-a", Name: "otp", Version: "1.0.0"},
		State:    L,
	}
	attachPluginRef(L, plugin)
	engine := &PluginEngine{
		plugins:  map[string]*LoadedPlugin{"otp": plugin},
		commands: NewCommandRegistry(),
	}
	engine.injectCommandAPI(L, "otp")
	if err := L.DoString(`
__jn_internal.register_command("otp", function(args, event)
  return true, { message = "本次临时验证码是 123456", memory = "none" }
end, {})
`); err != nil {
		t.Fatal(err)
	}
	node, args, _ := engine.commands.Match("/otp")
	if node == nil {
		t.Fatal("结构化回复命令未注册")
	}
	consumed, reply, execution, err := engine.execCommandWithExecution(node, args, EventData{
		MessageType: "group", GroupID: 1001, UserID: 42, MessageID: 88,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !consumed || reply != "本次临时验证码是 123456" {
		t.Fatalf("结构化回复解析错误 consumed=%v reply=%q", consumed, reply)
	}
	if execution.OutputMemory != PluginMemoryNone {
		t.Fatalf("memory override=%q，期望 none", execution.OutputMemory)
	}
}

func TestDirectSendExecutionIsFinishedWithoutFinishingParent(t *testing.T) {
	L := lua.NewState()
	defer L.Close()
	plugin := &LoadedPlugin{
		Manifest: Manifest{PPID: "plugin-a", Name: "sender", Version: "1.0.0"},
		State:    L,
	}
	attachPluginRef(L, plugin)
	sink := &captureMemorySink{}
	engine := &PluginEngine{memorySink: sink, plugins: map[string]*LoadedPlugin{"sender": plugin}}

	direct := engine.executionForSend(L, "sender")
	if direct.Entry != "direct_send" || direct.Status != "running" {
		t.Fatalf("unexpected direct execution: %+v", direct)
	}
	engine.finishDirectSendExecution(direct, "completed")

	parent := PluginExecutionContext{ID: "command-1", Entry: "command", Status: "running"}
	engine.finishDirectSendExecution(parent, "completed")
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.executions) != 2 {
		t.Fatalf("execution records=%d，期望 direct running/completed 两条", len(sink.executions))
	}
	if sink.executions[0].Status != "running" || sink.executions[1].Status != "completed" || sink.executions[1].FinishedAt == nil {
		t.Fatalf("unexpected execution lifecycle: %+v", sink.executions)
	}
}
