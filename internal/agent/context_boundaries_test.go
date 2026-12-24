package agent

import (
	"context"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RomiChan/websocket"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"JuanNiang-Neo/internal/adapter"
	"JuanNiang-Neo/internal/agent/skill"
	"JuanNiang-Neo/internal/core/models"
	memory "JuanNiang-Neo/internal/memory"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
	memservice "JuanNiang-Neo/internal/memory/service"
)

type contextCaptureModel struct{ input string }

func (m *contextCaptureModel) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	for _, msg := range msgs {
		m.input += msg.Content + "\n"
	}
	return &schema.Message{Role: schema.Assistant, Content: "__NO_REPLY__"}, nil
}

type contextWorkingStore struct {
	mu    sync.Mutex
	items []modules.WorkingMessage
}

func (s *contextWorkingStore) Append(_ context.Context, _ string, m modules.WorkingMessage, _ int, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = append(s.items, m)
	return nil
}
func (s *contextWorkingStore) List(context.Context, string) ([]modules.WorkingMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]modules.WorkingMessage(nil), s.items...), nil
}
func (s *contextWorkingStore) Len(context.Context, string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items), nil
}
func (s *contextWorkingStore) Clear(context.Context, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = nil
	return nil
}

func TestAgentContextUsesOnlyVisibleV2Evidence(t *testing.T) {
	h, db := newDedupTestHago(t)
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	ctx := context.Background()
	d := memdao.NewDao(db)
	if err := d.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	svc := memservice.NewService(d, &contextWorkingStore{}, nil, nil, memservice.Config{CheckWorkingEvidence: true})
	h.MemoryV2 = &memory.Runtime{Service: svc}
	area, err := h.DAO.ChatArea.GetOrCreate(ctx, models.AreaTypeGroup, 456)
	if err != nil {
		t.Fatal(err)
	}
	var withdrawnID int64
	for i, content := range []string{"VISIBLE_V2_CONTEXT", "WITHDRAWN_CONTEXT"} {
		record := models.ChatRecord{ChatAreaID: area.ID, UserID: 123, Role: "user", Source: models.ChatSourceUser, SourceRef: []string{"101", "102"}[i], Content: content}
		if err := h.DAO.ChatRecord.Create(ctx, &record); err != nil {
			t.Fatal(err)
		}
		if err := svc.ObserveTurn(ctx, modules.ObserveTurnRequest{ChatAreaID: area.ID, ChatRecordID: &record.ID, Message: modules.WorkingMessage{Role: "user", Source: "user", MessageID: record.SourceRef, Content: content}}); err != nil {
			t.Fatal(err)
		}
		withdrawnID = record.ID
	}
	if _, err := svc.ForgetEvidence(ctx, withdrawnID, 123, "withdrawn"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ObserveTurn(ctx, modules.ObserveTurnRequest{ChatAreaID: area.ID, Message: modules.WorkingMessage{Role: "user", Source: "user", Content: "验证码：123456"}}); err != nil {
		t.Fatal(err)
	}

	// 平台仍保留撤销/敏感正文，也不能经独立历史接口重新注入。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	h.Adapter = adapter.New(adapter.Config{Addr: addr, Enable: true})
	if err := h.Adapter.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Adapter.Stop(context.Background()) })
	conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	var historyCalls atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var req struct {
				Action string `json:"action"`
				Echo   any    `json:"echo"`
			}
			if err := conn.ReadJSON(&req); err != nil {
				return
			}
			data := map[string]any{"role": "member"}
			if req.Action == "get_group_msg_history" || req.Action == "get_friend_msg_history" {
				historyCalls.Add(1)
				data = map[string]any{"messages": []map[string]any{{"message_id": 101, "raw_message": "WITHDRAWN_CONTEXT 验证码：123456"}}}
			}
			if err := conn.WriteJSON(map[string]any{"status": "ok", "retcode": 0, "echo": req.Echo, "data": data}); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("mock OneBot 未退出")
		}
	})
	if err := conn.WriteJSON(map[string]any{"self_id": 999}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for h.Adapter.Status().ConnCount == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if h.Adapter.Status().ConnCount == 0 {
		t.Fatal("mock OneBot 未连接")
	}
	capture := &contextCaptureModel{}
	h.EinoAgent, err = adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{Name: "context-test", Model: capture, Handlers: []adk.ChatModelAgentMiddleware{&JuanNiangMiddleware{h: h}, &MemoryContextMiddleware{h: h}}})
	if err != nil {
		t.Fatal(err)
	}
	h.handleMessage(ctx, []adapter.Event{groupMsg(543210)}, area, ReplySettings{})
	if !strings.Contains(capture.input, "VISIBLE_V2_CONTEXT") || strings.Contains(capture.input, "WITHDRAWN_CONTEXT") || strings.Contains(capture.input, "123456") || historyCalls.Load() != 0 {
		t.Fatalf("V2 证据边界失效: historyCalls=%d context=%s", historyCalls.Load(), capture.input)
	}
	policy, err := svc.GetPolicy(ctx, area.ID)
	if err != nil {
		t.Fatal(err)
	}
	policy.ChatAreaID, policy.ScopeKey, policy.ID, policy.Enabled = area.ID, "chat_area:"+area.ID, "", false
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	capture.input = ""
	h.handleMessage(ctx, []adapter.Event{groupMsg(543211)}, area, ReplySettings{})
	if strings.Contains(capture.input, "VISIBLE_V2_CONTEXT") || historyCalls.Load() != 0 {
		t.Fatalf("区域禁用被绕过: %s", capture.input)
	}
}
func (m *contextCaptureModel) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	msg, err := m.Generate(ctx, msgs, opts...)
	return schema.StreamReaderFromArray([]*schema.Message{msg}), err
}
func (m *contextCaptureModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func TestSkillReferencesRespectPromptLifecycle(t *testing.T) {
	h, db := newDedupTestHago(t)
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	ctx := context.Background()
	persona := models.Prompt{ID: "review-persona", Name: "persona", Type: models.PromptTypePersonality, Content: "REVIEW_CORE_SINGLE_INJECTION", IsActive: true}
	disabled := models.Prompt{ID: "review-disabled", Name: "disabled", Type: models.PromptTypeCustom, Content: "REVIEW_DISABLED_CONTENT", IsActive: false}
	if err := h.DAO.Prompt.Create(ctx, &persona); err != nil {
		t.Fatal(err)
	}
	if err := h.DAO.Prompt.Create(ctx, &disabled); err != nil {
		t.Fatal(err)
	}
	h.Skills.AddSkill(&skill.SkillConfig{ID: "review-skill", Name: "review", Keywords: []string{"你好机器人"}, IsActive: true, PromptRefs: []string{persona.ID, disabled.ID}})
	capture := &contextCaptureModel{}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{Name: "review-agent", Model: capture, Handlers: []adk.ChatModelAgentMiddleware{&JuanNiangMiddleware{h: h}}})
	if err != nil {
		t.Fatal(err)
	}
	h.EinoAgent = agent
	h.handleMessage(ctx, []adapter.Event{groupMsg(543210)}, nil, ReplySettings{})
	coreCount := strings.Count(capture.input, persona.Content)
	disabledPresent := strings.Contains(capture.input, disabled.Content)
	if coreCount != 1 || disabledPresent {
		t.Fatalf("Prompt 生命周期或去重失效: coreCount=%d disabledPresent=%t", coreCount, disabledPresent)
	}
}
