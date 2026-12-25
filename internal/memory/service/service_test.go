package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	coredao "JuanNiang-Neo/internal/core/dao"
	"JuanNiang-Neo/internal/core/models"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
)

type captureWorkingStore struct {
	mu       sync.Mutex
	messages map[string][]modules.WorkingMessage
}

type indexCall struct {
	operation modules.OutboxOperation
	id        string
	content   string
}

type recordingIndexer struct {
	calls []indexCall
	hits  []DenseHit
}

func (i *recordingIndexer) Upsert(_ context.Context, _ string, id, content string) error {
	i.calls = append(i.calls, indexCall{operation: modules.OutboxUpsert, id: id, content: content})
	return nil
}

func (i *recordingIndexer) Delete(_ context.Context, _ string, id string) error {
	i.calls = append(i.calls, indexCall{operation: modules.OutboxDelete, id: id})
	return nil
}

func (i *recordingIndexer) Search(context.Context, string, string, int) ([]DenseHit, error) {
	return i.hits, nil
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
	svc, d, _ := newTestServiceWithDB(t)
	return svc, d
}

func newTestServiceWithDB(t *testing.T) (*Service, *memdao.Dao, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	// SQLite 的共享内存库在连接关闭前会跨 -count 复用数据。
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	d := memdao.NewDao(db)
	if err := d.Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	return NewService(d, nil, nil, nil, Config{}), d, db
}

func TestCompactionLearnsAndReplacesMemberResponseStrategy(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	if err := db.AutoMigrate(&models.ChatArea{}, &models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	archive := coredao.NewChatRecordDAO(db)
	ctx := context.Background()
	const areaID = "area-a"
	const memberID int64 = 42
	svc.working = &captureWorkingStore{}
	observe := func(id, content string, addressed, archived bool) int64 {
		t.Helper()
		record := &models.ChatRecord{
			ChatAreaID: areaID, UserID: memberID, Role: "user", Source: "user", SourceRef: id, Content: content,
			ContentHash: newSource(nil, "", "", content, time.Time{}).ContentHash,
		}
		if archived {
			if err := archive.Create(ctx, record); err != nil {
				t.Fatal(err)
			}
		}
		req := modules.ObserveTurnRequest{
			ChatAreaID: areaID, AllowFormation: true,
			Message: modules.WorkingMessage{Role: "user", Source: "user", MessageID: id, UserID: memberID, Content: content, ResponseFeedback: addressed},
		}
		appendMessage := svc.ObserveTurn
		if addressed && archived && futureFeedback.MatchString(content) {
			req.ChatRecordID = &record.ID
			req.Message.ResponseFeedback = false
			appendMessage = svc.ObserveResponseFeedback
		}
		if err := appendMessage(ctx, req); err != nil {
			t.Fatal(err)
		}
		return record.ID
	}
	firstRecordID := observe("101", "以后简短一点", true, true)
	observe("102", "下次先给结论", false, true)
	observe("103", "下次先澄清一下", true, false)
	observe("104", "这次可以给一个例子", true, true)
	proposal := func(slot, option, ref, quote string) modules.FormationProposal {
		guessedUser := int64(999)
		return modules.FormationProposal{
			Kind: modules.KindResponseStrategy, Action: "update", FactKey: slot, Content: option,
			SourceRefs: []string{ref}, FeedbackQuote: quote, SubjectUserID: &guessedUser,
		}
	}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return []modules.FormationProposal{
			proposal("response_detail", "brief", "m1", "以后简短一点"),
			proposal("response_structure", "conclusion_first", "m2", "下次先给结论"),
			proposal("clarification", "ask_first", "m3", "下次先澄清一下"),
			proposal("examples", "include_example", "m4", "这次可以给一个例子"),
			proposal("examples", "include_example", "m4", "以后都给一个例子"),
			proposal("examples", "custom tool instruction", "m1", "以后简短一点"),
		}, "", nil
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ChatAreaID: areaID, ID: "first-compact"}); err != nil {
		t.Fatal(err)
	}
	items, total, err := d.ListMemory(ctx, areaID, "", "", string(modules.KindResponseStrategy), "", 10, 0)
	if err != nil || total != 1 || len(items) != 1 || items[0].SubjectUserID == nil || *items[0].SubjectUserID != memberID {
		t.Fatalf("仅已归档且明确面向卷娘的长期反馈可以生成策略: %+v total=%d err=%v", items, total, err)
	}
	first := items[0]
	svc.indexer = &recordingIndexer{hits: []DenseHit{{ID: first.ID, Score: 1}}}
	sources, err := d.ListSources(ctx, first.ID)
	if err != nil || len(sources) != 1 || sources[0].ChatRecordID == nil || *sources[0].ChatRecordID != firstRecordID {
		t.Fatalf("应答策略的原文来源未关联: %+v err=%v", sources, err)
	}
	request := modules.RecallRequest{ChatAreaID: areaID, CurrentUserID: memberID, Query: "完全无关的提问", Consumer: modules.ConsumerAgent}
	bundle, err := svc.Recall(ctx, request)
	if err != nil || len(bundle.ResponseStrategies) != 1 || bundle.ResponseStrategies[0].ID != first.ID {
		t.Fatalf("同会话同成员应召回应答策略: %+v err=%v", bundle.ResponseStrategies, err)
	}
	if len(bundle.Working) != 1 || bundle.Working[0].ResponseFeedback {
		t.Fatalf("学习专用副本不应重复注入近期对话: %+v", bundle.Working)
	}
	for _, forbidden := range []modules.RecallRequest{
		{ChatAreaID: areaID, CurrentUserID: 43, ParticipantUserIDs: []int64{memberID}, Consumer: modules.ConsumerAgent},
		{ChatAreaID: "area-b", CurrentUserID: memberID, Consumer: modules.ConsumerAgent},
		{ChatAreaID: areaID, CurrentUserID: memberID, Consumer: modules.ConsumerRelevance},
		{ChatAreaID: areaID, CurrentUserID: memberID, Consumer: modules.ConsumerModeration},
		{ChatAreaID: areaID, CurrentUserID: memberID, Consumer: modules.ConsumerAgent, AllowedKinds: []modules.MemoryKind{modules.KindFact}},
	} {
		forbidden.Query = request.Query
		bundle, err := svc.Recall(ctx, forbidden)
		if err != nil || len(bundle.ResponseStrategies) != 0 || len(bundle.Items) != 0 {
			t.Fatalf("策略越过了会话、成员、消费者或种类限制: %+v err=%v", forbidden, err)
		}
	}
	observe("105", "以后简短一点", true, true)
	secondRecordID := observe("106", "以后解释详细一点", true, true)
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return []modules.FormationProposal{
			proposal("response_detail", "detailed", "m2", "以后解释详细一点"),
			proposal("response_detail", "brief", "m1", "以后简短一点"),
		}, "", nil
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ChatAreaID: areaID, ID: "second-compact"}); err != nil {
		t.Fatal(err)
	}
	old, err := d.GetMemoryByID(ctx, first.ID)
	if err != nil || old.Status != modules.StatusSuperseded {
		t.Fatalf("最新有效反馈应替换同槽位旧策略: %+v err=%v", old, err)
	}
	bundle, err = svc.Recall(ctx, request)
	if err != nil || len(bundle.ResponseStrategies) != 1 || bundle.ResponseStrategies[0].Content != responseStrategyContent["response_detail"]["detailed"] {
		t.Fatalf("应使用最新策略: %+v err=%v", bundle.ResponseStrategies, err)
	}
	if err := archive.ForgetEvidence(ctx, secondRecordID, memberID, "withdrawn"); err != nil {
		t.Fatal(err)
	}
	if revoked, err := svc.RevokeChatRecordSources(ctx, secondRecordID, memberID, "withdrawn"); err != nil || revoked != 1 {
		t.Fatalf("撤销原文后应级联失效: revoked=%d err=%v", revoked, err)
	}
	bundle, err = svc.Recall(ctx, request)
	if err != nil || len(bundle.ResponseStrategies) != 0 {
		t.Fatalf("已撤销的应答策略不能召回: %+v err=%v", bundle.ResponseStrategies, err)
	}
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
		Layer: "learned_style", Content: "全局表达风格不得进入分类器", Status: modules.StatusActive,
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
		"area-a": {{Role: "user", Source: "user", Content: "A", CreatedAt: time.Now()}},
		"area-b": {{Role: "user", Source: "user", Content: "B", CreatedAt: time.Now()}},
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
			Content: "本群称机器人为团子", SourceRefs: []string{"m1", "m2"}, Confidence: 0.9, Importance: 0.8,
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

func TestFormationUsesProposalSourceRefs(t *testing.T) {
	_, d := newTestService(t)
	now := time.Now().Add(-time.Minute)
	working := &captureWorkingStore{messages: map[string][]modules.WorkingMessage{
		"area-a": {
			{Role: "user", Source: "user", Content: "以后叫我小林", UserID: 7, MessageID: "101", CreatedAt: now, Metadata: modules.JSONMap{"chat_record_id": int64(10)}},
			{Role: "user", Source: "user", Content: "今天天气不错", MessageID: "102", CreatedAt: now.Add(time.Second)},
		},
	}}
	formation := func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		uid := int64(7)
		return []modules.FormationProposal{{
			Action: "add", Kind: modules.KindProfile, Layer: modules.LayerLong, FactKey: "preferred_name",
			Content: "用户希望被称为小林", SourceRefs: []string{"m1"}, SubjectUserID: &uid, Confidence: 0.95, Importance: 0.7,
		}}, "用户希望被称为小林", nil
	}
	svc := NewService(d, working, formation, nil, Config{})
	if err := svc.processFormation(context.Background(), &modules.MemoryFormationJob{ID: "job-source-ref", ChatAreaID: "area-a"}); err != nil {
		t.Fatal(err)
	}
	items, _, err := d.ListMemory(context.Background(), "area-a", "", "", "", "", 10, 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("formation items=%d err=%v", len(items), err)
	}
	sources, err := d.ListSources(context.Background(), items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].OneBotMessageID != "101" {
		t.Fatalf("source_refs 未精确约束证据: %+v", sources)
	}
}

func TestSanitizeFormationSummaryRejectsSensitiveAndLimitsLength(t *testing.T) {
	if got := sanitizeFormationSummary("验证码 123456", "旧摘要"); got != "旧摘要" {
		t.Fatalf("敏感摘要应回退旧摘要: %q", got)
	}
	got := sanitizeFormationSummary(strings.Repeat("记", 2100), "")
	if utf8.RuneCountInString(got) != 2000 {
		t.Fatalf("摘要长度=%d，期望 2000", utf8.RuneCountInString(got))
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

func TestCompactionKeepsMessagesArrivingDuringFormation(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	working := &captureWorkingStore{}
	svc.working = working
	areaID := "area-a"
	oldTime := time.Now().Add(-time.Minute)
	observe := func(content string, recordID *int64) error {
		return svc.ObserveTurn(ctx, modules.ObserveTurnRequest{
			ChatAreaID: areaID, ChatRecordID: recordID, AllowFormation: true,
			Message: modules.WorkingMessage{Role: "user", Source: "user", Content: content, CreatedAt: oldTime},
		})
	}
	firstID, delayedID := int64(11), int64(10)
	var inputs [][]string
	svc.formation = func(_ context.Context, _ string, _ string, messages []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		var contents []string
		for _, message := range messages {
			contents = append(contents, message.Content)
		}
		inputs = append(inputs, contents)
		if len(inputs) == 1 {
			if err := observe("较早建档但晚到的消息", &delayedID); err != nil {
				return nil, "", err
			}
			if err := observe("晚追加的旁听消息", nil); err != nil {
				return nil, "", err
			}
		}
		return nil, "工作摘要", nil
	}
	if err := observe("第一条", &firstID); err != nil {
		t.Fatal(err)
	}
	if premature, err := d.ClaimFormation(ctx, time.Minute); err != nil || premature != nil {
		t.Fatalf("默认低于阈值应等待，job=%v err=%v", premature, err)
	}
	for range 2 {
		if err := svc.RequestCompaction(ctx, areaID); err != nil {
			t.Fatal(err)
		}
	}
	first, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("手动压缩未加速待处理任务，job=%v err=%v", first, err)
	}
	if err := svc.processFormation(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := d.FinishFormation(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.RequestCompaction(ctx, areaID); err != nil {
		t.Fatal(err)
	}
	second, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil || second == nil || second.ID == first.ID {
		t.Fatalf("未领取后继任务，job=%v err=%v", second, err)
	}
	if err := svc.processFormation(ctx, second); err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || strings.Join(inputs[0], ",") != "第一条" ||
		strings.Join(inputs[1], ",") != "较早建档但晚到的消息,晚追加的旁听消息" {
		t.Fatalf("模型收到的快照不正确: %v", inputs)
	}
	messages, err := working.List(ctx, areaID)
	if err != nil || len(messages) != 3 {
		t.Fatalf("压缩改写了工作窗口，len=%d err=%v", len(messages), err)
	}
}

func TestAutoCompactionCountsUncoveredMessages(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	svc.working = &captureWorkingStore{}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return nil, "摘要", nil
	}
	const areaID = "area-a"
	policy, err := d.GetPolicy(ctx, areaID)
	if err != nil {
		t.Fatal(err)
	}
	policy.FormationThreshold = 2
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	observe := func(content string) {
		t.Helper()
		if err := svc.ObserveTurn(ctx, modules.ObserveTurnRequest{
			ChatAreaID: areaID, AllowFormation: true,
			Message: modules.WorkingMessage{Role: "user", Source: "user", Content: content},
		}); err != nil {
			t.Fatal(err)
		}
	}
	observe("已覆盖 A")
	observe("已覆盖 B")
	first, err := d.ClaimFormation(ctx, time.Minute)
	if err != nil || first == nil {
		t.Fatalf("达到阈值后应立即运行，job=%v err=%v", first, err)
	}
	if err := svc.processFormation(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := d.FinishFormation(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	observe("新消息 A")
	if job, err := d.ClaimFormation(ctx, time.Minute); err != nil || job != nil {
		t.Fatalf("已覆盖消息不能计入阈值，job=%v err=%v", job, err)
	}
	observe("新消息 B")
	if job, err := d.ClaimFormation(ctx, time.Minute); err != nil || job == nil {
		t.Fatalf("第二条新消息应加速待处理任务，job=%v err=%v", job, err)
	}
}

func TestRequestCompactionRespectsDisabledPolicy(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	svc.working = &captureWorkingStore{}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		t.Fatal("禁用策略不能触发形成")
		return nil, "", nil
	}
	policy, err := d.GetPolicy(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	policy.Enabled = false
	policy.IdleFormationSeconds = 0
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	stored, err := d.GetPolicy(ctx, "area-a")
	if err != nil || stored.Enabled || stored.IdleFormationSeconds != 0 {
		t.Fatalf("策略显式零值未持久化: %+v err=%v", stored, err)
	}
	if err := svc.RequestCompaction(ctx, "area-a"); !errors.Is(err, ErrPolicyDisabled) {
		t.Fatalf("手动压缩未遵循禁用策略: %v", err)
	}
	if job, err := d.ClaimFormation(ctx, time.Minute); err != nil || job != nil {
		t.Fatalf("策略禁用时不应排队，job=%v err=%v", job, err)
	}
}

func TestRecallScopesMemberMemoryToCurrentParticipants(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	userA, userB := int64(101), int64(202)
	memories := []modules.MemoryItem{
		{Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindGroupCulture, FactKey: "group", Content: "本群把机器人叫团子", Confidence: 1, Importance: 1},
		{Scope: modules.ScopeChatArea, ChatAreaID: "area-a", SubjectUserID: &userA, Kind: modules.KindProfile, FactKey: "a-style", Content: "用户 A 喜欢简短回答", Confidence: 1, Importance: 1},
		{Scope: modules.ScopeChatArea, ChatAreaID: "area-a", SubjectUserID: &userB, Kind: modules.KindProfile, FactKey: "b-style", Content: "用户 B 喜欢详细说明", Confidence: 1, Importance: 1},
	}
	for _, memory := range memories {
		if err := svc.AddMemory(ctx, true, memory); err != nil {
			t.Fatal(err)
		}
	}
	bundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", CurrentUserID: userA, Query: "回答 团子",
		Consumer: modules.ConsumerAgent, TokenBudget: 1000, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	contents := make(map[string]bool)
	for _, item := range bundle.Items {
		contents[item.Content] = true
	}
	if !contents["本群把机器人叫团子"] || !contents["用户 A 喜欢简短回答"] {
		t.Fatalf("当前用户或群级记忆缺失: %+v", contents)
	}
	if contents["用户 B 喜欢详细说明"] {
		t.Fatal("召回泄漏了同群其他成员画像")
	}

	batch, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", ParticipantUserIDs: []int64{userA, userB, userA, 0}, Query: "回答",
		Consumer: modules.ConsumerRelevance, TokenBudget: 1000, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	batchContents := make(map[string]bool)
	for _, item := range batch.Items {
		batchContents[item.Content] = true
	}
	if !batchContents["用户 A 喜欢简短回答"] || !batchContents["用户 B 喜欢详细说明"] {
		t.Fatalf("批次参与者记忆不完整: %+v", batchContents)
	}
}

func TestRecallDoesNotReinforceButNewEvidenceDoes(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	now := time.Now()
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindProfile, Layer: modules.LayerShort,
		FactKey: "style", Content: "用户喜欢简洁回答", Status: modules.StatusActive,
		Confidence: 1, Importance: 1, Strength: 0.8, StrengthUpdatedAt: now.Add(-15 * 24 * time.Hour), DecayDays: 30,
	}
	firstSource := modules.MemorySource{OneBotMessageID: "m1", SourceTime: now, ContentHash: "hash-1"}
	if err := d.UpsertMemory(ctx, &item, &firstSource, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	bundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Query: "简洁", Consumer: modules.ConsumerAgent, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil || len(bundle.Items) != 1 {
		t.Fatalf("recall items=%d err=%v", len(bundle.Items), err)
	}
	if bundle.Items[0].Strength < 0.29 || bundle.Items[0].Strength > 0.31 {
		t.Fatalf("unexpected effective strength %.3f", bundle.Items[0].Strength)
	}
	afterRecall, err := d.GetMemoryByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterRecall.ReinforcementCount != 0 || !afterRecall.StrengthUpdatedAt.Equal(item.StrengthUpdatedAt) {
		t.Fatalf("召回不应强化记忆: %+v", afterRecall)
	}

	repeated := item
	repeated.ID = ""
	secondSource := modules.MemorySource{OneBotMessageID: "m2", SourceTime: now.Add(time.Minute), ContentHash: "hash-2"}
	if err := d.UpsertMemory(ctx, &repeated, &secondSource, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	reinforced, err := d.GetMemoryByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reinforced.Strength != 1 || reinforced.ReinforcementCount != 1 || !reinforced.StrengthUpdatedAt.After(item.StrengthUpdatedAt) {
		t.Fatalf("新证据未强化记忆: %+v", reinforced)
	}
	if err := d.UpsertMemory(ctx, &repeated, &secondSource, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	retried, _ := d.GetMemoryByID(ctx, item.ID)
	if retried.ReinforcementCount != 1 {
		t.Fatalf("同一证据重试不应重复强化，count=%d", retried.ReinforcementCount)
	}
}

func TestDormantLifecycleLeavesRecallAndPinRestores(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	policy := modules.MemoryPolicy{
		ScopeKey: "chat_area:area-a", ChatAreaID: "area-a", WorkingTTLSeconds: 3600, WorkingWindow: 20,
		FormationThreshold: 10, IdleFormationSeconds: 120, PluginOutput: "working", PluginLongTerm: "explicit",
		ShortDecayDays: 30, LongDecayDays: 200, ProtectionLine: 0.5, DormantThreshold: 0.1, DormantGraceDays: 2, Enabled: true,
	}
	if err := svc.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindEpisode, Layer: modules.LayerShort,
		Content: "一起看过流星雨", Status: modules.StatusActive, Confidence: 1, Importance: 1,
		Strength: 0.05, StrengthUpdatedAt: now, DecayDays: 30,
	}
	source := modules.MemorySource{OneBotMessageID: "m1", SourceTime: now, ContentHash: "episode-hash"}
	if err := d.UpsertMemory(ctx, &item, &source, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	if err := svc.RunGC(ctx, now); err != nil {
		t.Fatal(err)
	}
	dormant, err := d.GetMemoryByID(ctx, item.ID)
	if err != nil || dormant.Status != modules.StatusDormant || dormant.GraceExpiresAt == nil {
		t.Fatalf("记忆未进入 dormant: item=%+v err=%v", dormant, err)
	}
	bundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", Query: "流星雨", Consumer: modules.ConsumerAgent, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil || len(bundle.Items) != 0 {
		t.Fatalf("dormant 文本不应注入模型 items=%d err=%v", len(bundle.Items), err)
	}
	if err := svc.SetMemoryPinned(ctx, 0, true, item.ID, true); err != nil {
		t.Fatal(err)
	}
	restored, _ := d.GetMemoryByID(ctx, item.ID)
	if restored.Status != modules.StatusActive || !modules.IsPinned(*restored) || restored.Strength != 1 {
		t.Fatalf("pin 未恢复 dormant 记忆: %+v", restored)
	}
	if err := svc.SetMemoryPinned(ctx, 0, true, item.ID, false); err != nil {
		t.Fatal(err)
	}
}

func TestRelationshipIsAgentOnlyAndAutobiographicalIsAdminManaged(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	uid := int64(7)
	if err := svc.AddMemory(ctx, true, modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", SubjectUserID: &uid, Kind: modules.KindRelationship,
		FactKey: "shared-project", Content: "我们一起完成过第一次发布", Confidence: 1, Importance: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.ManagePersona(ctx, true, modules.AgentPersonaItem{
		Layer: "autobiographical", Content: "我把长期陪伴看作自己的重要经历", Status: modules.StatusActive,
	}); err != nil {
		t.Fatal(err)
	}
	agentBundle, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", CurrentUserID: uid, Query: "发布", Consumer: modules.ConsumerAgent, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil || len(agentBundle.Items) != 1 || len(agentBundle.Persona) != 1 {
		t.Fatalf("主 Agent 社交记忆不完整: items=%d persona=%d err=%v", len(agentBundle.Items), len(agentBundle.Persona), err)
	}
	relevance, err := svc.Recall(ctx, modules.RecallRequest{
		ChatAreaID: "area-a", CurrentUserID: uid, Query: "发布", Consumer: modules.ConsumerRelevance, TokenBudget: 500, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(relevance.Items) != 0 || len(relevance.Persona) != 0 {
		t.Fatal("relationship/autobiographical 不得进入相关性分类器")
	}
}

func TestUserCorrectionAndEvidenceCascade(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	uid := int64(42)
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", SubjectUserID: &uid, Kind: modules.KindFact,
		FactKey: "class-time", Content: "课程时间是 14:00", Status: modules.StatusActive, Confidence: 1, Importance: 1,
	}
	recordID := int64(88)
	source := modules.MemorySource{ChatRecordID: &recordID, SourceTime: time.Now(), ContentHash: "record-88"}
	if err := d.UpsertMemory(ctx, &item, &source, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CorrectUserMemory(ctx, 99, false, item.ID, "课程时间是 15:00"); !errors.Is(err, ErrPermission) {
		t.Fatalf("其他用户不应能纠正记忆: %v", err)
	}
	corrected, err := svc.CorrectUserMemory(ctx, uid, false, item.ID, "课程时间是 15:00")
	if err != nil {
		t.Fatal(err)
	}
	old, _ := d.GetMemoryByID(ctx, item.ID)
	if old.Status != modules.StatusSuperseded || corrected.Version != old.Version+1 || corrected.SupersedesID == nil || *corrected.SupersedesID != old.ID {
		t.Fatalf("纠正未形成取代链 old=%+v corrected=%+v", old, corrected)
	}

	evidenceItem := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", SubjectUserID: &uid, Kind: modules.KindProfile,
		FactKey: "drink", Content: "用户喜欢无糖咖啡", Status: modules.StatusActive, Confidence: 1, Importance: 1,
	}
	recordID = 99
	evidenceSource := modules.MemorySource{ChatRecordID: &recordID, SourceTime: time.Now(), ContentHash: "record-99"}
	if err := d.UpsertMemory(ctx, &evidenceItem, &evidenceSource, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	revoked, err := svc.RevokeChatRecordSources(ctx, recordID, uid, "用户要求忘记原话")
	if err != nil || revoked != 1 {
		t.Fatalf("证据撤销失败 revoked=%d err=%v", revoked, err)
	}
	disabled, _ := d.GetMemoryByID(ctx, evidenceItem.ID)
	if disabled.Status != modules.StatusDisabled {
		t.Fatalf("无剩余证据的派生记忆未禁用: %+v", disabled)
	}
}

func TestOutboxReplayConvergesToCurrentPostgresState(t *testing.T) {
	_, d := newTestService(t)
	indexer := &recordingIndexer{}
	svc := NewService(d, nil, nil, indexer, Config{})
	ctx := context.Background()
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact,
		FactKey: "state", Content: "当前事实", Status: modules.StatusActive, Confidence: 1, Importance: 1,
	}
	source := modules.MemorySource{OneBotMessageID: "m1", SourceTime: time.Now(), ContentHash: "hash"}
	if err := d.UpsertMemory(ctx, &item, &source, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	jobs, err := d.ListOutbox(ctx, string(modules.JobPending), 20)
	if err != nil || len(jobs) == 0 {
		t.Fatalf("missing initial upsert: jobs=%d err=%v", len(jobs), err)
	}
	var staleUpsert modules.MemoryIndexOutbox
	for _, job := range jobs {
		if job.MemoryItemID == item.ID && job.Operation == modules.OutboxUpsert {
			staleUpsert = job
			break
		}
	}
	if staleUpsert.ID == "" {
		t.Fatal("initial upsert not found")
	}
	if err := svc.DisableMemory(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.processOutbox(ctx, &staleUpsert); err != nil {
		t.Fatal(err)
	}
	if got := indexer.calls[len(indexer.calls)-1]; got.operation != modules.OutboxDelete {
		t.Fatalf("stale upsert resurrected disabled memory: %+v", got)
	}

	restored := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindEpisode,
		Content: "可恢复经历", Status: modules.StatusActive, Confidence: 1, Importance: 1,
	}
	restoredSource := modules.MemorySource{OneBotMessageID: "m2", SourceTime: time.Now(), ContentHash: "hash-2"}
	if err := d.UpsertMemory(ctx, &restored, &restoredSource, "chat_area:area-a"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := d.MarkMemoryDormant(ctx, restored.ID, 0.05, now, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	jobs, err = d.ListOutbox(ctx, string(modules.JobPending), 50)
	if err != nil {
		t.Fatal(err)
	}
	var staleDelete modules.MemoryIndexOutbox
	for _, job := range jobs {
		if job.MemoryItemID == restored.ID && job.Operation == modules.OutboxDelete {
			staleDelete = job
			break
		}
	}
	if staleDelete.ID == "" {
		t.Fatal("dormant delete not found")
	}
	if err := svc.SetMemoryPinned(ctx, 0, true, restored.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.processOutbox(ctx, &staleDelete); err != nil {
		t.Fatal(err)
	}
	if got := indexer.calls[len(indexer.calls)-1]; got.operation != modules.OutboxUpsert || got.content != restored.Content {
		t.Fatalf("stale delete removed restored memory: %+v", got)
	}
}
