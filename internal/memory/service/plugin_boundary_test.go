package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"JuanNiang-Neo/internal/memory/modules"
)

func TestPluginExtractionPreservesOriginAndConsumerBoundary(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	svc.working = &captureWorkingStore{}
	policy, err := d.GetPolicy(ctx, "area-a")
	if err != nil {
		t.Fatal(err)
	}
	policy.PluginLongTerm = "extract"
	if err := d.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	if err := svc.ObservePluginOutput(ctx, modules.ObserveTurnRequest{
		ChatAreaID: "area-a", AllowFormation: true,
		Message: modules.WorkingMessage{
			SourceRef: "11111111-1111-1111-1111-111111111111", MessageID: "200",
			Content: "本群已经启用自动提醒", CreatedAt: time.Now(),
			Metadata: modules.JSONMap{"plugin_ppid": "plugin-reminder", "allow_extract": true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return []modules.FormationProposal{{Action: "add", Kind: modules.KindGroupCulture, FactKey: "reminder_enabled", Content: "本群已经启用自动提醒", SourceRefs: []string{"m1"}, Confidence: 1, Importance: 0.8}}, "", nil
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ID: "extract-job", ChatAreaID: "area-a"}); err != nil {
		t.Fatal(err)
	}
	items, total, err := d.ListMemory(ctx, "area-a", "", "", "", "", 10, 0)
	if err != nil || total != 1 {
		t.Fatalf("items=%+v total=%d err=%v", items, total, err)
	}
	item := items[0]
	sources, err := d.ListSources(ctx, item.ID)
	if err != nil || len(sources) != 1 || sources[0].SourceType != "plugin" || sources[0].PluginExecutionID == nil {
		t.Fatalf("sources=%+v err=%v", sources, err)
	}
	if item.PluginPPID != "plugin-reminder" || item.PluginExecutionID == nil {
		t.Fatalf("插件来源未正确保留: %+v", item)
	}
	for _, consumer := range []modules.Consumer{modules.ConsumerRelevance, modules.ConsumerModeration} {
		bundle, err := svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "area-a", Query: "自动提醒", Consumer: consumer})
		if err != nil || len(bundle.Items) != 0 {
			t.Fatalf("consumer=%s bundle=%+v err=%v", consumer, bundle, err)
		}
	}
	// 旧版本只在 sources 留下 execution ID，条目自身没有插件归属。
	if err := d.SavePluginExecution(ctx, &modules.PluginExecution{ID: *item.PluginExecutionID, PluginPPID: "plugin-reminder", PluginName: "reminder", Entry: "command", Status: "done", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&modules.MemoryItem{}).Where("id = ?", item.ID).Updates(map[string]any{"plugin_ppid": "", "plugin_execution_id": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&modules.MemorySource{}).Where("memory_item_id = ?", item.ID).Update("plugin_ppid", "").Error; err != nil {
		t.Fatal(err)
	}
	svc.indexer = &recordingIndexer{hits: []DenseHit{{ID: item.ID, Score: 1}}}
	for _, consumer := range []modules.Consumer{modules.ConsumerRelevance, modules.ConsumerModeration} {
		bundle, err := svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "area-a", Query: "自动提醒", Consumer: consumer})
		if err != nil || len(bundle.Items) != 0 {
			t.Fatalf("旧来源越过分类器边界: consumer=%s bundle=%+v err=%v", consumer, bundle, err)
		}
	}
	for _, filter := range []struct{ ppid, execution string }{{"plugin-reminder", ""}, {"", *item.PluginExecutionID}} {
		rows, n, err := d.ListMemory(ctx, "area-a", filter.ppid, filter.execution, "", "", 10, 0)
		if err != nil || n != 1 || len(rows) != 1 {
			t.Fatalf("旧插件条目筛选丢失: %+v total=%d err=%v", rows, n, err)
		}
	}
}

func TestFormationWithMultiplePluginsKeepsEverySource(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	svc.working = &captureWorkingStore{messages: map[string][]modules.WorkingMessage{"area-a": {
		{Role: "assistant", Source: "plugin", SourceRef: "11111111-1111-1111-1111-111111111111", MessageID: "1", Content: "群里称提醒为催更", CreatedAt: time.Now(), Metadata: modules.JSONMap{"plugin_ppid": "plugin-a", "allow_extract": true}},
		{Role: "assistant", Source: "plugin", SourceRef: "22222222-2222-2222-2222-222222222222", MessageID: "2", Content: "大家都用催更表示提醒", CreatedAt: time.Now(), Metadata: modules.JSONMap{"plugin_ppid": "plugin-b", "allow_extract": true}},
	}}}
	svc.formation = func(context.Context, string, string, []modules.WorkingMessage) ([]modules.FormationProposal, string, error) {
		return []modules.FormationProposal{{Action: "add", Kind: modules.KindGroupCulture, Content: "群里称提醒为催更", SourceRefs: []string{"m1", "m2"}, Confidence: 1, Importance: 1}}, "", nil
	}
	if err := svc.processFormation(ctx, &modules.MemoryFormationJob{ID: "mixed", ChatAreaID: "area-a"}); err != nil {
		t.Fatal(err)
	}
	for _, ppid := range []string{"plugin-a", "plugin-b"} {
		rows, n, err := d.ListMemory(ctx, "area-a", ppid, "", "", "", 10, 0)
		if err != nil || n != 1 || len(rows) != 1 || rows[0].PluginPPID != "" {
			t.Fatalf("多来源筛选错误: %+v n=%d err=%v", rows, n, err)
		}
	}
	for _, consumer := range []modules.Consumer{modules.ConsumerRelevance, modules.ConsumerModeration} {
		bundle, err := svc.Recall(ctx, modules.RecallRequest{ChatAreaID: "area-a", Query: "催更", Consumer: consumer})
		if err != nil || len(bundle.Items) != 0 {
			t.Fatalf("多来源进入分类器: %+v err=%v", bundle, err)
		}
	}
}

func TestStateMemoryRequiresFutureBoundedExpiry(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	now := time.Now()
	past, near, far := now.Add(-time.Hour), now.Add(time.Hour), now.Add(181*24*time.Hour)
	for _, tc := range []struct {
		name    string
		expires *time.Time
		valid   bool
	}{{"missing", nil, false}, {"past", &past, false}, {"future", &near, true}, {"too_far", &far, false}} {
		t.Run(tc.name, func(t *testing.T) {
			err := svc.AddMemory(ctx, true, modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindState, Content: "游戏进行中", ExpiresAt: tc.expires})
			if tc.valid && err != nil || !tc.valid && !errors.Is(err, ErrInvalidProposal) {
				t.Fatalf("valid=%t err=%v", tc.valid, err)
			}
		})
	}
}

func TestGCExpiresMoreThanOneTTLBatch(t *testing.T) {
	svc, _, db := newTestServiceWithDB(t)
	now := time.Now()
	expired := now.Add(-time.Hour)
	items := make([]modules.MemoryItem, 501)
	for i := range items {
		items[i] = modules.MemoryItem{ID: fmt.Sprintf("ttl-%04d", i), Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindState, Content: "expired", Status: modules.StatusActive, Strength: 1, StrengthUpdatedAt: now, ExpiresAt: &expired}
	}
	if err := db.CreateInBatches(&items, 100).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RunGC(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.Model(&modules.MemoryItem{}).Where("status = ?", modules.StatusExpired).Count(&n).Error; err != nil || n != 501 {
		t.Fatalf("过期批次不完整 n=%d err=%v", n, err)
	}
}

func TestPluginFactSlotsAreScopedByPPID(t *testing.T) {
	svc, d := newTestService(t)
	ctx := context.Background()
	uid := int64(42)
	for i, ppid := range []string{"plugin-a", "plugin-b"} {
		p := modules.PluginMemoryProposal{ExecutionID: fmt.Sprintf("11111111-1111-1111-1111-%012d", i+1), ChatAreaID: "area-a", PluginPPID: ppid, Kind: modules.KindFact, Content: ppid + " 已开启提醒", DedupeKey: "reminder_enabled", SubjectUserID: &uid}
		if err := svc.ProposePluginMemory(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := d.ListMemory(ctx, "area-a", "", "", "", "", 10, 0)
	if err != nil || total != 2 {
		t.Fatalf("items=%+v total=%d err=%v", items, total, err)
	}
	for _, item := range items {
		if item.Status != modules.StatusActive || item.Version != 1 {
			t.Fatalf("插件间槽位冲突: %+v", items)
		}
	}
	update := modules.PluginMemoryProposal{ExecutionID: "11111111-1111-1111-1111-000000000003", ChatAreaID: "area-a", PluginPPID: "plugin-a", Kind: modules.KindFact, Content: "plugin-a 已关闭提醒", DedupeKey: "reminder_enabled", SubjectUserID: &uid}
	if err := svc.ProposePluginMemory(ctx, update); err != nil {
		t.Fatal(err)
	}
	active, n, err := d.ListMemory(ctx, "area-a", "", "", "", string(modules.StatusActive), 10, 0)
	if err != nil || n != 2 {
		t.Fatalf("更新影响其他插件: %+v total=%d err=%v", active, n, err)
	}
	for _, item := range active {
		if item.PluginPPID == "plugin-a" && (item.Content != update.Content || item.Version != 2) {
			t.Fatalf("插件更新未生成新版本: %+v", item)
		}
	}
}

func TestDecayScanAdvancesPastPinnedItems(t *testing.T) {
	svc, d, db := newTestServiceWithDB(t)
	ctx := context.Background()
	now := time.Now()
	pinnedAt := now.Add(-400 * 24 * time.Hour)
	items := make([]modules.MemoryItem, 0, 501)
	for i := 0; i < 500; i++ {
		items = append(items, modules.MemoryItem{ID: fmt.Sprintf("pin-%03d", i), Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact, Content: "pinned", Status: modules.StatusActive, Strength: 1, StrengthUpdatedAt: pinnedAt, DecayDays: 200, PinnedAt: &pinnedAt})
	}
	items = append(items, modules.MemoryItem{ID: "victim", Scope: modules.ScopeChatArea, ChatAreaID: "area-a", Kind: modules.KindFact, Content: "already decayed", Status: modules.StatusActive, Strength: 1, StrengthUpdatedAt: now.Add(-300 * 24 * time.Hour), DecayDays: 200})
	if err := db.CreateInBatches(&items, 100).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := svc.RunGC(ctx, now.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	victim, err := d.GetMemoryByID(ctx, "victim")
	if err != nil || victim.Status != modules.StatusDormant || modules.EffectiveStrength(*victim, now) != 0 {
		t.Fatalf("GC 漏掉固定记忆之后的条目: victim=%+v err=%v", victim, err)
	}
}
