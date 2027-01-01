package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"
)

func TestPassiveCultureRequiresIndependentSupport(t *testing.T) {
	msg := func(user int64, id string) modules.WorkingMessage {
		return modules.WorkingMessage{
			Role: "user", Source: "user", UserID: user, MessageID: id, Content: "泡茶会迟到请奶茶只是玩笑", CreatedAt: time.Now()}
	}
	for _, tc := range []struct {
		name     string
		messages []modules.WorkingMessage
		want     bool
	}{
		{"one remark", []modules.WorkingMessage{msg(1, "1")}, false},
		{"same event replay", []modules.WorkingMessage{msg(1, "1"), msg(1, "1"), msg(1, "1")}, false},
		{"assistant echo", []modules.WorkingMessage{msg(1, "1"), {Role: "assistant", Source: "agent", Content: "确实只是玩笑"}}, false},
		{"two members", []modules.WorkingMessage{msg(1, "1"), msg(2, "2")}, true},
		{"one member two remarks", []modules.WorkingMessage{msg(1, "1"), msg(1, "2")}, false},
		{"one member repeats", []modules.WorkingMessage{msg(1, "1"), msg(1, "2"), msg(1, "3")}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, d := newTestService(t)
			svc.working = &captureWorkingStore{messages: map[string][]modules.WorkingMessage{"a": tc.messages}}
			svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
				refs := make([]string, len(tc.messages))
				for i := range refs {
					refs[i] = fmt.Sprintf("m%d", i+1)
				}
				return []modules.FormationProposal{{Action: "add", Kind: modules.KindGroupCulture, FactKey: "late_rule", Content: "迟到请奶茶只是玩笑", SourceRefs: refs, Confidence: 1}}, "暂时聊到迟到请奶茶的玩笑", nil
			}
			if err := svc.processFormation(context.Background(), &modules.MemoryFormationJob{ID: "j", ChatAreaID: "a"}); err != nil {
				t.Fatal(err)
			}
			_, n, err := d.ListMemory(context.Background(), "a", "", "", "", "", 10, 0)
			if err != nil || (n > 0) != tc.want {
				t.Fatalf("memory count=%d want persisted=%v err=%v", n, tc.want, err)
			}
		})
	}
	// 直接对话中的真实用户事实允许一次提取；其他人的画像或无精确来源不允许。
	u := int64(1)
	m := msg(1, "1")
	m.Metadata = modules.JSONMap{"chat_record_id": int64(1)}
	p := modules.FormationProposal{Kind: modules.KindProfile, Content: "希望称为阿岚", SubjectUserID: &u, SourceRefs: []string{"m1"}}
	if !formationSupport(p, []modules.WorkingMessage{m}) {
		t.Fatal("direct evidence rejected")
	}
	u = 2
	if formationSupport(p, []modules.WorkingMessage{m}) {
		t.Fatal("wrong member accepted")
	}
	p.SourceRefs = nil
	if formationSupport(p, []modules.WorkingMessage{m}) {
		t.Fatal("missing refs accepted")
	}
}

func TestPassiveSupportSurvivesFormationBatches(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	working := &captureWorkingStore{}
	svc.working = working
	calls := 0
	svc.formation = func(_ context.Context, _, _ string, messages []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		calls++
		refs := []string{}
		for i := range messages {
			refs = append(refs, fmt.Sprintf("m%d", i+1))
		}
		return []modules.FormationProposal{{Action: "add", Kind: modules.KindGroupCulture, FactKey: "bot_alias", Content: "群内称机器人为蓝莓团子", SourceRefs: refs}}, "群内称呼", nil
	}
	for i := 1; i <= 2; i++ {
		_ = working.Append(ctx, "a", modules.WorkingMessage{ObservationID: fmt.Sprint(i), Role: "user", Source: "user", UserID: int64(i), MessageID: fmt.Sprint(i), Content: "蓝莓团子就是机器人", CreatedAt: time.Now()}, 100, time.Hour)
		if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ID: fmt.Sprint(i), ChatAreaID: "a"}); err != nil {
			t.Fatal(err)
		}
	}
	items, n, err := d.ListMemory(ctx, "a", "", "", "", "", 10, 0)
	if err != nil || n != 1 || items[0].FactKey != "bot_nickname" {
		t.Fatalf("across-window support lost: %+v %v", items, err)
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ID: "replay", ChatAreaID: "a"}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("covered evidence invoked model again: %d", calls)
	}
}

func TestFormationSkipsEchoesAndConsumedCommands(t *testing.T) {
	for index, messages := range [][]modules.WorkingMessage{
		{{Role: "assistant", Source: "agent", Content: "记住了周五四点"}},
		{{Role: "user", Source: "user", Content: "/livecheck"}, {Role: "assistant", Source: "plugin", Content: "签到成功", Metadata: modules.JSONMap{"allow_extract": false}}},
	} {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			svc, d := newTestService(t)
			svc.working = &captureWorkingStore{messages: map[string][]modules.WorkingMessage{"a": messages}}
			svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
				t.Fatal("no new user evidence should not call model")
				return nil, "", nil
			}
			if err := svc.processFormation(context.Background(), &modules.MemoryFormationJob{ID: "j", ChatAreaID: "a"}); err != nil {
				t.Fatal(err)
			}
			state, err := d.GetWorkingState(context.Background(), "a")
			if err != nil || state == nil || state.MessageCount != 1 {
				t.Fatalf("cursor didn't advance: %+v %v", state, err)
			}
		})
	}
}

func TestExplicitFeedbackLearnsAllSlotsAndRevokes(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	if err := db.AutoMigrate(&models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	content := "以后给我排障建议时，先说结论，再给必要步骤，最好附一个最小例子。"
	record := models.ChatRecord{ChatAreaID: "a", UserID: 610001, Role: "user", Source: "user", SourceRef: "101", Content: content, ContentHash: newSource(nil, "", "", content, time.Now()).ContentHash}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	svc.working = &captureWorkingStore{}
	if err := svc.ObserveResponseFeedback(ctx, modules.ObserveTurnRequest{ChatAreaID: "a", ChatRecordID: &record.ID, Message: modules.WorkingMessage{Role: "user", Source: "user", UserID: record.UserID, MessageID: "101", Content: content}}); err != nil {
		t.Fatal(err)
	}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return []modules.FormationProposal{{Action: "add", Kind: modules.KindResponseStrategy, FactKey: "response_detail", Content: "detailed", SourceRefs: []string{"m1"}, FeedbackQuote: content}}, "用户要求以后排障先说结论，再给必要步骤，最好附一个最小例子。", nil
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ID: "j", ChatAreaID: "a"}); err != nil {
		t.Fatal(err)
	}
	items, n, err := d.ListMemory(ctx, "a", "", "", string(modules.KindResponseStrategy), "active", 10, 0)
	if err != nil || n != 2 {
		t.Fatalf("multi-slot feedback missing: %+v %v", items, err)
	}
	keys := map[string]bool{}
	for _, i := range items {
		keys[i.FactKey] = true
		if i.SubjectUserID == nil || *i.SubjectUserID != record.UserID {
			t.Fatal("wrong feedback subject")
		}
	}
	if !keys["response_strategy:response_structure"] || !keys["response_strategy:examples"] {
		t.Fatal(keys)
	}
	state, _ := d.GetWorkingState(ctx, "a")
	if state.Summary != "" {
		t.Fatalf("feedback-only batch polluted summary: %q", state.Summary)
	}
	if _, err := svc.ForgetEvidence(ctx, record.ID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	_, n, _ = d.ListMemory(ctx, "a", "", "", string(modules.KindResponseStrategy), "active", 10, 0)
	if n != 0 {
		t.Fatal("revoked feedback still active")
	}
}

func TestFeedbackIgnoresQuotesNegationAndTemporaryRequests(t *testing.T) {
	for _, content := range []string{"这次附一个例子", "他说以后先给结论", "以后不要先给结论", "如果以后先给结论会怎么样", "以后给我评价一下“先给结论”这句话"} {
		m := modules.WorkingMessage{Role: "user", Source: "user", UserID: 1, MessageID: "1", ResponseFeedback: true, Content: content}
		if p := explicitResponseStrategies([]modules.WorkingMessage{m}); len(p) != 0 {
			t.Fatalf("not a preference: %q -> %+v", content, p)
		}
	}
	m := modules.WorkingMessage{Role: "user", Source: "user", UserID: 1, MessageID: "1", ResponseFeedback: true, Content: "以后不要举例子，先给步骤。"}
	p := explicitResponseStrategies([]modules.WorkingMessage{m})
	if len(p) != 2 {
		t.Fatalf("negative examples should be their own finite option: %+v", p)
	}
	mixed := "以后叫我阿岚，回答排障问题时请先说结论，再给必要步骤。我们群泡茶会改为周五四点。"
	clean := stripResponseFeedback(mixed)
	if !strings.Contains(clean, "阿岚") || !strings.Contains(clean, "周五四点") || strings.Contains(clean, "结论") || strings.Contains(clean, "步骤") {
		t.Fatalf("mixed evidence lost or polluted: %s", clean)
	}
}

func TestEffectiveStatusFiltersBeforeGC(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	past, future := time.Now().Add(-time.Second), time.Now().Add(time.Hour)
	for _, item := range []modules.MemoryItem{
		{ID: "expired", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindState, Content: "旧游戏", Status: modules.StatusActive, ExpiresAt: &past},
		{ID: "active", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindState, Content: "当前游戏", Status: modules.StatusActive, ExpiresAt: &future},
		{ID: "disabled", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindState, Content: "禁用游戏", Status: modules.StatusDisabled, ExpiresAt: &past},
		{ID: "other", Scope: modules.ScopeChatArea, ChatAreaID: "b", Kind: modules.KindState, Content: "外区游戏", Status: modules.StatusActive, ExpiresAt: &past},
	} {
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"active", "expired", "disabled"} {
		items, n, err := svc.ListMemory(ctx, "a", "", "", "", status, 1, 0)
		if err != nil || n != 1 || len(items) != 1 || string(items[0].EffectiveStatus) != status {
			t.Fatalf("%s count/filter mismatch: %+v n=%d %v", status, items, n, err)
		}
	}
	item, err := d.GetMemoryByID(ctx, "expired")
	if err != nil || item.Status != modules.StatusActive {
		t.Fatal("listing changed durable state")
	}
	if err := svc.SetMemoryPinned(ctx, 0, true, "expired", true); err == nil {
		t.Fatal("pin revived expired state")
	}
	if _, err := svc.CorrectUserMemory(ctx, 0, true, "expired", "新状态"); err == nil {
		t.Fatal("correction revived expired state without fresh TTL")
	}
}

func TestFormedSlotsConvergeAliasesWithoutCrossingScopes(t *testing.T) {
	_, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	u := int64(42)
	seed := []modules.MemoryItem{
		{ID: "old-1", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindGroupCulture, FactKey: "regular_meeting_time", Content: "例会周六十点", Status: modules.StatusActive, Version: 1},
		{ID: "old-2", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindGroupCulture, FactKey: "meeting_time", Content: "例会周六十点", Status: modules.StatusActive, Version: 2},
		{ID: "other-area", Scope: modules.ScopeChatArea, ChatAreaID: "b", Kind: modules.KindGroupCulture, FactKey: "meeting_time", Content: "另一个群", Status: modules.StatusActive},
		{ID: "other-member", Scope: modules.ScopeChatArea, ChatAreaID: "a", SubjectUserID: &u, Kind: modules.KindFact, FactKey: "meeting_time", Content: "私人日程", Status: modules.StatusActive},
		{ID: "other-event", Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindGroupCulture, FactKey: "rehearsal_time", Content: "周五排练", Status: modules.StatusActive},
		{ID: "plugin", Scope: modules.ScopeChatArea, ChatAreaID: "a", PluginPPID: "p", Kind: modules.KindState, FactKey: "regular_meeting_time", Content: "插件状态", Status: modules.StatusActive},
	}
	for _, item := range seed {
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	newItem := modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: "a", Kind: modules.KindGroupCulture, FactKey: "recurring_meeting_time", Content: "例会改到周六十一点", Metadata: modules.JSONMap{"formation": true}}
	if err := d.UpsertMemory(ctx, &newItem, nil, "chat_area:a"); err != nil {
		t.Fatal(err)
	}
	if newItem.FactKey != "meeting_time" || newItem.Version != 3 || newItem.SupersedesID == nil {
		t.Fatalf("no canonical version: %+v", newItem)
	}
	for _, id := range []string{"old-1", "old-2"} {
		row, _ := d.GetMemoryByID(ctx, id)
		if row.Status != modules.StatusSuperseded {
			t.Fatalf("stale alias active: %+v", row)
		}
	}
	for _, id := range []string{"other-area", "other-member", "other-event", "plugin"} {
		row, _ := d.GetMemoryByID(ctx, id)
		if row.Status != modules.StatusActive {
			t.Fatalf("unrelated row changed: %+v", row)
		}
	}
	// 逐字内容相同的另一个模型命名也复用现有 key；不同用户和不同值不靠相似度强并。
	p := modules.FormationProposal{Kind: modules.KindGroupCulture, FactKey: "new_random_name", Content: "例会改到周六十一点。"}
	if key := normalizeFormationKey(p, []modules.MemoryItem{newItem}); key != "meeting_time" {
		t.Fatal(key)
	}
	p.Content = "另一场例会在周六十点"
	if key := normalizeFormationKey(p, []modules.MemoryItem{newItem}); key != "new_random_name" {
		t.Fatal("merged different fact")
	}
	var outbox []modules.MemoryIndexOutbox
	db.Where("operation = ?", modules.OutboxDelete).Find(&outbox)
	if len(outbox) != 2 {
		t.Fatalf("old aliases not removed from index: %+v", outbox)
	}
}

func TestFormationCatalogExcludesPrivateAndPluginSources(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	user, other := int64(1), int64(2)
	past := time.Now().Add(-time.Hour)
	seed := []modules.MemoryItem{
		{ID: "group", ChatAreaID: "a", Kind: modules.KindGroupCulture},
		{ID: "member", ChatAreaID: "a", SubjectUserID: &user, Kind: modules.KindProfile},
		{ID: "other-member", ChatAreaID: "a", SubjectUserID: &other, Kind: modules.KindProfile},
		{ID: "other-area", ChatAreaID: "b", Kind: modules.KindFact},
		{ID: "expired", ChatAreaID: "a", ExpiresAt: &past, Kind: modules.KindState},
		{ID: "plugin-source", ChatAreaID: "a", Kind: modules.KindState},
	}
	for _, item := range seed {
		item.Scope = modules.ScopeChatArea
		item.Status = modules.StatusActive
		item.FactKey = item.ID
		item.Content = item.ID
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	source := modules.MemorySource{ID: "plugin-source", MemoryItemID: "plugin-source", PluginPPID: "p"}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	items, err := svc.FormationCatalog(ctx, "a", []modules.WorkingMessage{{UserID: 1}})
	if err != nil || len(items) != 2 {
		t.Fatalf("catalog leaked: %+v %v", items, err)
	}
	items, err = d.FormationCatalog(ctx, "a", nil)
	if err != nil || len(items) != 1 || items[0].ID != "group" {
		t.Fatalf("no-current-user catalog leaked: %+v %v", items, err)
	}
}

func TestRecallSkipsCurrentInputBeforeTokenBudget(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	svc.working = &captureWorkingStore{messages: map[string][]modules.WorkingMessage{"a": {
		{Role: "user", Source: "user", MessageID: "old", Content: "之前约定周五四点"},
		{Role: "assistant", Source: "plugin", MessageID: "101", Content: "插件状态"},
		{Role: "user", Source: "user", MessageID: "101", Content: strings.Repeat("当前已在输入中", 200)},
	}}}
	bundle, err := svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "a", Consumer: modules.ConsumerAgent, TokenBudget: 80, ExcludeWorkingMessageIDs: []string{"101"}})
	if err != nil || len(bundle.Working) != 2 || bundle.Working[0].MessageID != "old" || bundle.Working[1].Source != "plugin" || bundle.Tokens > 80 {
		t.Fatalf("current batch displaced history or erased plugin: %+v %v", bundle, err)
	}
}
