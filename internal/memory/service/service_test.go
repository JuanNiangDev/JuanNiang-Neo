package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type captureWorkingStore struct {
	mu       sync.Mutex
	messages map[string][]modules.WorkingMessage
}

func (s *captureWorkingStore) Append(_ context.Context, areaID string, message modules.WorkingMessage, _ int, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.messages == nil {
		s.messages = make(map[string][]modules.WorkingMessage)
	}
	s.messages[areaID] = append(s.messages[areaID], message)
	return nil
}

func (s *captureWorkingStore) List(_ context.Context, areaID string) ([]modules.WorkingMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]modules.WorkingMessage(nil), s.messages[areaID]...), nil
}

func (s *captureWorkingStore) Len(_ context.Context, areaID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.messages[areaID]), nil
}

func (s *captureWorkingStore) Clear(_ context.Context, areaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.messages, areaID)
	return nil
}

func newTestService(t *testing.T) (*Service, *memdao.Dao) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	d := memdao.NewDao(db)
	if err := d.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	return NewService(d, nil, nil, nil, Config{}), d
}

func TestPluginProposalIsScopedIdempotentAndSensitiveSafe(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	uid := int64(42)
	proposal := modules.PluginMemoryProposal{
		ExecutionID: "11111111-1111-1111-1111-111111111111",
		ChatAreaID:  "area-a", PluginPPID: "plugin-a", Kind: modules.KindFact,
		Content: "用户在本群启用了提醒", DedupeKey: "reminder:42", SubjectUserID: &uid,
	}
	if err := svc.ProposePluginMemory(ctx, proposal); err != nil {
		t.Fatal(err)
	}
	if err := svc.ProposePluginMemory(ctx, proposal); err != nil {
		t.Fatal(err)
	}
	items, total, err := d.ListMemory(ctx, "area-a", "", "", "", "", 10, 0)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("幂等写入失败 total=%d items=%d err=%v", total, len(items), err)
	}

	proposal.Content = "验证码：123456"
	proposal.DedupeKey = "otp"
	if err := svc.ProposePluginMemory(ctx, proposal); !errors.Is(err, ErrSensitive) {
		t.Fatalf("敏感内容应被拒绝，实际 %v", err)
	}
}

func TestRecallNeverCrossesChatAreaAndDeleteQueuesOutbox(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	for _, tc := range []struct{ area, content string }{{"area-a", "只属于群 A 的暗号"}, {"area-b", "只属于群 B 的秘密"}} {
		if err := svc.AddMemory(ctx, true, modules.MemoryItem{
			Scope: modules.ScopeChatArea, ChatAreaID: tc.area, Kind: modules.KindFact,
			FactKey: "secret", Content: tc.content, Confidence: 1, Importance: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Query: "秘密暗号", Consumer: modules.ConsumerAgent,
		TokenBudget: 1000, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range bundle.Items {
		if item.Content == "只属于群 B 的秘密" {
			t.Fatal("召回泄漏了其他 ChatArea")
		}
	}
	if len(bundle.Items) == 0 {
		t.Fatal("当前 ChatArea 记忆未召回")
	}
	if err := svc.DisableMemory(ctx, bundle.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	outbox, err := svc.ListOutbox(ctx, string(modules.JobPending), 20)
	if err != nil {
		t.Fatal(err)
	}
	foundDelete := false
	for _, job := range outbox {
		if job.MemoryItemID == bundle.Items[0].ID && job.Operation == modules.OutboxDelete && job.Namespace == "chat_area:area-a" {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatal("禁用记忆未生成 namespace delete outbox")
	}
}

func TestRecallConsumerWhitelistsCannotBeExpanded(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	if err := svc.ManagePersona(ctx, true, modules.AgentPersonaItem{
		Layer: "core", Content: "全局人格不得进入分类器", Status: modules.StatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddMemory(ctx, true, modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact,
		FactKey: "bot-name", Content: "机器人在本群叫团子", Confidence: 1, Importance: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddMemory(ctx, true, modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact,
		FactKey: "plugin-private", Content: "插件内部开关已经启用", Confidence: 1, Importance: 1,
		PluginPPID: "plugin-a",
	}); err != nil {
		t.Fatal(err)
	}

	relevance, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Query: "机器人团子插件开关", Consumer: modules.ConsumerRelevance,
		TokenBudget: 1000, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(relevance.Persona) != 0 {
		t.Fatal("相关性分类器不应读取全局人格")
	}
	foundBotName := false
	for _, item := range relevance.Items {
		if item.Content == "插件内部开关已经启用" {
			t.Fatal("相关性分类器不应读取插件长期私有事实")
		}
		if item.Content == "机器人在本群叫团子" {
			foundBotName = true
		}
	}
	if !foundBotName {
		t.Fatal("相关性分类器应能读取当前 ChatArea 的机器人称呼")
	}

	moderation, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Query: "机器人团子", Consumer: modules.ConsumerModeration,
		AllowedKinds: []modules.MemoryKind{modules.KindFact}, TokenBudget: 1000, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(moderation.Persona) != 0 || len(moderation.Items) != 0 {
		t.Fatal("调用者不应通过 allowed_kinds 扩大违禁检测白名单")
	}
}

func TestPluginOutputRespectsChatAreaPolicy(t *testing.T) {
	_, d := newTestService(t)
	working := &captureWorkingStore{}
	svc := NewService(d, working, nil, nil, Config{})
	ctx := context.Background()
	policy := modules.MemoryPolicy{
		ScopeKey: "chat_area:area-a", ChatAreaID: "area-a", WorkingTTLSeconds: 3600,
		WorkingWindow: 20, FormationThreshold: 10, IdleFormationSeconds: 120,
		PluginOutput: "none", PluginLongTerm: "extract", Enabled: true,
	}
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	req := modules.ObserveTurnRequest{
		ChatAreaID: "area-a", AllowFormation: true,
		Message: modules.WorkingMessage{Content: "插件输出", CreatedAt: time.Now()},
	}
	if err := svc.ObservePluginOutput(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := len(working.messages["area-a"]); got != 0 {
		t.Fatalf("ChatArea policy=none 时不应写入工作记忆，实际 %d", got)
	}

	policy.ID = ""
	policy.PluginOutput = "working"
	policy.PluginLongTerm = "explicit"
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	if err := svc.ObservePluginOutput(ctx, req); err != nil {
		t.Fatal(err)
	}
	if got := len(working.messages["area-a"]); got != 1 {
		t.Fatalf("working 策略应写入一次工作记忆，实际 %d", got)
	}
}

func TestWorkingSummaryIsOnlyRecalledByMainAgent(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	if err := d.SaveWorkingState(ctx, &modules.MemoryWorkingState{
		ChatAreaID: "area-a", Summary: "本群最近正在讨论发布安排",
	}); err != nil {
		t.Fatal(err)
	}
	agentBundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Consumer: modules.ConsumerAgent, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range agentBundle.Items {
		if item.Source == "working_summary" && item.Content == "本群最近正在讨论发布安排" {
			found = true
		}
	}
	if !found {
		t.Fatal("主 Agent 未召回当前 ChatArea 工作摘要")
	}

	relevanceBundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Consumer: modules.ConsumerRelevance, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range relevanceBundle.Items {
		if item.Source == "working_summary" {
			t.Fatal("相关性分类器不应读取主 Agent 的运行摘要")
		}
	}
}

func TestManagePersonaRejectsInvalidLifecycleState(t *testing.T) {
	svc, _ := newTestService(t)
	err := svc.ManagePersona(context.Background(), true, modules.AgentPersonaItem{
		Layer: "learned_style", Content: "候选表达风格", Status: modules.StatusSuperseded,
	})
	if !errors.Is(err, ErrInvalidProposal) {
		t.Fatalf("人格条目不应接受 superseded 状态，实际 %v", err)
	}
}

func TestResolvePluginOutputPolicyUsesMostRestrictiveLayer(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	areaPolicy := modules.MemoryPolicy{
		ScopeKey: "chat_area:area-a", ChatAreaID: "area-a", WorkingTTLSeconds: 3600,
		WorkingWindow: 20, FormationThreshold: 10, IdleFormationSeconds: 120,
		PluginOutput: "working", PluginLongTerm: "extract", Enabled: true,
	}
	if err := svc.SavePolicy(ctx, &areaPolicy); err != nil {
		t.Fatal(err)
	}
	pluginPolicy := modules.PluginMemoryPolicy{PluginPPID: "plugin-a", Output: "working", LongTerm: "explicit"}
	if err := svc.SavePluginPolicy(ctx, &pluginPolicy); err != nil {
		t.Fatal(err)
	}
	observe, extract, err := svc.ResolvePluginOutputPolicy(ctx, "area-a", "plugin-a", "working", true)
	if err != nil {
		t.Fatal(err)
	}
	if !observe || extract {
		t.Fatalf("插件 explicit 覆盖应保留工作记忆但关闭提取，observe=%v extract=%v", observe, extract)
	}
	pluginPolicy.Output = "none"
	pluginPolicy.ID = ""
	if err := svc.SavePluginPolicy(ctx, &pluginPolicy); err != nil {
		t.Fatal(err)
	}
	observe, extract, err = svc.ResolvePluginOutputPolicy(ctx, "area-a", "plugin-a", "working", true)
	if err != nil {
		t.Fatal(err)
	}
	if observe || extract {
		t.Fatalf("插件 none 覆盖必须阻断所有输出记忆，observe=%v extract=%v", observe, extract)
	}
}

func TestPluginExecutionAuditAndOutboxRetry(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	execution := modules.PluginExecution{
		ID: "11111111-1111-1111-1111-111111111111", PluginPPID: "plugin-a", PluginName: "天气",
		Entry: "command", Status: "running", TriggerChatAreaID: "area-a", StartedAt: time.Now(),
	}
	if err := svc.RecordExecution(ctx, execution); err != nil {
		t.Fatal(err)
	}
	executions, total, err := svc.ListPluginExecutions(ctx, "area-a", "plugin-a", "running", 10, 0)
	if err != nil || total != 1 || len(executions) != 1 {
		t.Fatalf("插件 execution 审计查询失败 total=%d len=%d err=%v", total, len(executions), err)
	}

	if err := svc.AddMemory(ctx, true, modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact,
		Content: "用于测试索引重试", FactKey: "retry", Confidence: 1, Importance: 1,
	}); err != nil {
		t.Fatal(err)
	}
	jobs, err := svc.ListOutbox(ctx, string(modules.JobPending), 10)
	if err != nil || len(jobs) == 0 {
		t.Fatalf("未创建 outbox: len=%d err=%v", len(jobs), err)
	}
	job := jobs[0]
	if err := d.FinishOutbox(ctx, job.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.RetryOutbox(ctx, job.ID); err != nil {
		t.Fatal(err)
	}
	jobs, err = svc.ListOutbox(ctx, string(modules.JobPending), 10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, queued := range jobs {
		if queued.ID == job.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("手工重试未把 outbox 重新排队")
	}
}

func TestFormationWorkersSerializeAreaAndParallelizeAreas(t *testing.T) {
	_, d := newTestService(t)
	working := &captureWorkingStore{messages: map[string][]modules.WorkingMessage{
		"area-a": {{Role: "user", Content: "A", CreatedAt: time.Now()}},
		"area-b": {{Role: "user", Content: "B", CreatedAt: time.Now()}},
	}}
	started := make(chan string, 4)
	release := make(chan struct{})
	var mu sync.Mutex
	activeByArea := make(map[string]int)
	maxByArea := make(map[string]int)
	activeGlobal, maxGlobal := 0, 0
	formation := func(ctx context.Context, areaID, _ string, _ []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		mu.Lock()
		activeByArea[areaID]++
		if activeByArea[areaID] > maxByArea[areaID] {
			maxByArea[areaID] = activeByArea[areaID]
		}
		activeGlobal++
		if activeGlobal > maxGlobal {
			maxGlobal = activeGlobal
		}
		mu.Unlock()
		started <- areaID
		select {
		case <-release:
		case <-ctx.Done():
		}
		mu.Lock()
		activeByArea[areaID]--
		activeGlobal--
		mu.Unlock()
		return nil, "summary", nil
	}
	svc := NewService(d, working, formation, nil, Config{
		FormationPoll: 5 * time.Millisecond, FormationWorkers: 2, Lease: time.Second,
		OutboxPoll: time.Hour, GCPoll: time.Hour,
	})
	ctx := context.Background()
	for _, areaID := range []string{"area-a", "area-b"} {
		policy := modules.MemoryPolicy{
			ScopeKey: "chat_area:" + areaID, ChatAreaID: areaID, WorkingTTLSeconds: 3600,
			WorkingWindow: 20, FormationThreshold: 1, IdleFormationSeconds: 1,
			PluginOutput: "working", PluginLongTerm: "explicit", Enabled: true,
		}
		if err := svc.SavePolicy(ctx, &policy); err != nil {
			t.Fatal(err)
		}
		if err := svc.QueueFormation(ctx, areaID); err != nil {
			t.Fatal(err)
		}
	}
	// 同一 ChatArea 的重复排队应被 pending-area 唯一约束合并。
	if err := svc.QueueFormation(ctx, "area-a"); err != nil {
		t.Fatal(err)
	}
	svc.Start()
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case areaID := <-started:
			seen[areaID] = true
		case <-time.After(time.Second):
			close(release)
			_ = svc.Close()
			t.Fatal("不同 ChatArea 的 formation 未并行启动")
		}
	}
	mu.Lock()
	gotGlobal := maxGlobal
	gotAreaA := maxByArea["area-a"]
	mu.Unlock()
	close(release)
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	if gotGlobal < 2 {
		t.Fatalf("跨 ChatArea formation 最大并行=%d，期望至少 2", gotGlobal)
	}
	if gotAreaA > 1 {
		t.Fatalf("同 ChatArea formation 出现并行=%d", gotAreaA)
	}
}

func TestFormationPersistsSourcesAndCoveredCursor(t *testing.T) {
	_, d := newTestService(t)
	now := time.Now().Add(-time.Minute)
	working := &captureWorkingStore{messages: map[string][]modules.WorkingMessage{
		"area-a": {
			{Role: "user", Source: "user", Content: "大家称机器人为团子", MessageID: "101", CreatedAt: now, Metadata: modules.JSONMap{"chat_record_id": float64(10)}},
			{Role: "assistant", Source: "agent", Content: "好呀", CreatedAt: now.Add(time.Second), Metadata: modules.JSONMap{"chat_record_id": int64(11)}},
		},
	}}
	formationCalls := 0
	formation := func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		formationCalls++
		return []modules.FormationProposal{{
			Action: "add", Kind: modules.KindGroupCulture, FactKey: "bot_nickname",
			Content: "本群称机器人为团子", Confidence: 0.9, Importance: 0.8,
		}}, "群友称机器人为团子", nil
	}
	svc := NewService(d, working, formation, nil, Config{})
	job := &modules.MemoryFormationJob{ID: "job-a", ChatAreaID: "area-a"}
	if err := svc.processFormation(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	items, total, err := d.ListMemory(context.Background(), "area-a", "", "", "", "", 10, 0)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("formation item total=%d len=%d err=%v", total, len(items), err)
	}
	sources, err := d.ListSources(context.Background(), items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("formation sources=%d，期望 2", len(sources))
	}
	state, err := d.GetWorkingState(context.Background(), "area-a")
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.CoveredChatRecordID != 11 || state.MessageCount != 2 {
		t.Fatalf("unexpected working state: %+v", state)
	}
	if err := svc.processFormation(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if formationCalls != 1 {
		t.Fatalf("已覆盖窗口被重复形成，calls=%d", formationCalls)
	}
}

func TestFormationQueuedDuringRunningCreatesSuccessor(t *testing.T) {
	_, d := newTestService(t)
	ctx := context.Background()
	if err := d.EnqueueFormation(ctx, "area-a", time.Now()); err != nil {
		t.Fatal(err)
	}
	first, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("claim first job=%+v err=%v", first, err)
	}
	if err := d.EnqueueFormation(ctx, "area-a", time.Now()); err != nil {
		t.Fatal(err)
	}
	blocked, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if blocked != nil {
		t.Fatalf("同 ChatArea running 时不应领取后继任务: %+v", blocked)
	}
	if err := d.FinishFormation(ctx, first.ID, errors.New("provider unavailable")); err != nil {
		t.Fatal(err)
	}
	successor, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil || successor == nil {
		t.Fatalf("running 完成后未领取后继任务 job=%+v err=%v", successor, err)
	}
	if successor.ID == first.ID {
		t.Fatal("后继任务错误复用了已完成任务")
	}
}
