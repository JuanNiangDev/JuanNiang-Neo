package dao

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"JuanNiang-Neo/internal/core/models"
	"JuanNiang-Neo/internal/memory/modules"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresFormedAliasConcurrentConvergence(t *testing.T) {
	db, d := openPostgresMemoryTest(t)
	ctx := context.Background()
	area := uuid.NewString()
	for i, key := range []string{"regular_meeting_time", "meeting_time"} {
		item := modules.MemoryItem{ID: uuid.NewString(), Scope: modules.ScopeChatArea, ChatAreaID: area, Kind: modules.KindGroupCulture, Status: modules.StatusActive, FactKey: key, Content: "旧例会", Version: i + 1}
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := []string{"regular_meeting_time", "recurring_meeting_time", "meeting_time"}[i%3]
			item := modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: area, Kind: modules.KindGroupCulture, FactKey: key, Content: "新例会十一点", Metadata: modules.JSONMap{"formation": true}}
			errs <- d.UpsertMemory(ctx, &item, nil, "chat_area:"+area)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	items, n, err := d.ListMemory(ctx, area, "", "", "", "active", 20, 0)
	if err != nil || n != 1 || items[0].FactKey != "meeting_time" || items[0].Version != 3 {
		t.Fatalf("alias uniqueness/version failed: %+v %v", items, err)
	}
}

func TestPostgresPluginFactIndexUpgrade(t *testing.T) {
	db, _ := openPostgresMemoryTest(t)
	ctx := context.Background()
	schemaName := "memory_fix_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := db.Exec("CREATE SCHEMA " + schemaName).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schemaName + " CASCADE") })
	err := db.Connection(func(conn *gorm.DB) error {
		// Connection 回调给的是可变 statement；每次查询必须从干净 session 派生。
		conn = conn.Session(&gorm.Session{NewDB: true})
		if err := conn.Exec("SET search_path TO " + schemaName + ", public").Error; err != nil {
			return err
		}
		defer conn.Exec("SET search_path TO public")
		d := NewDao(conn)
		if err := d.Setup(ctx); err != nil {
			return err
		}
		if err := conn.Exec("DROP INDEX idx_memory_active_fact_by_plugin").Error; err != nil {
			return err
		}
		if err := conn.Exec("CREATE UNIQUE INDEX idx_memory_active_fact ON memory_items (scope,chat_area_id,COALESCE(subject_user_id,0),fact_key) WHERE status = 'active' AND fact_key <> '' AND deleted_at IS NULL").Error; err != nil {
			return err
		}
		first := modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: "index-upgrade", Kind: modules.KindFact, FactKey: "enabled", PluginPPID: "a", Content: "a enabled"}
		if err := d.UpsertMemory(ctx, &first, nil, "chat_area:index-upgrade"); err != nil {
			return err
		}
		if err := d.Setup(ctx); err != nil {
			return err
		}
		second := modules.MemoryItem{Scope: modules.ScopeChatArea, ChatAreaID: "index-upgrade", Kind: modules.KindFact, FactKey: "enabled", PluginPPID: "b", Content: "b enabled"}
		if err := d.UpsertMemory(ctx, &second, nil, "chat_area:index-upgrade"); err != nil {
			return err
		}
		var n int64
		if err := conn.Model(&modules.MemoryItem{}).Where("status = ?", modules.StatusActive).Count(&n).Error; err != nil {
			return err
		}
		if n != 2 {
			t.Fatalf("different plugins collided: %d", n)
		}
		// 重复启动保持幂等，数据库仍拒绝同插件、同事实槽位的第二个活跃值。
		if err := d.Setup(ctx); err != nil {
			return err
		}
		duplicate := first
		duplicate.ID = uuid.NewString()
		if err := conn.Create(&duplicate).Error; err == nil {
			t.Fatal("same-plugin duplicate slot bypassed unique index")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func openPostgresMemoryTest(t *testing.T) (*gorm.DB, *Dao) {
	t.Helper()
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm").Error; err != nil {
		t.Fatal(err)
	}
	dao := NewDao(db)
	ctx := context.Background()
	if err := dao.Setup(ctx); err != nil {
		t.Fatal(err)
	}
	return db, dao
}

func TestPostgresResponseStrategyUsesLiveEvidence(t *testing.T) {
	db, dao := openPostgresMemoryTest(t)
	ctx := context.Background()
	if err := db.AutoMigrate(&models.ChatArea{}, &models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	area := models.ChatArea{ID: uuid.NewString(), AreaType: models.AreaTypeGroup, TargetID: 12345}
	if err := db.Create(&area).Error; err != nil {
		t.Fatal(err)
	}
	record := models.ChatRecord{
		ChatAreaID: area.ID, UserID: 42, Source: models.ChatSourceUser, Role: "user", SourceRef: "801",
		Content: "以后简短一点", ContentHash: "feedback-hash",
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: area.ID, SubjectUserID: &record.UserID,
		Kind: modules.KindResponseStrategy, FactKey: "response_strategy:response_detail", Content: "简短回复",
	}
	source := modules.MemorySource{OneBotMessageID: record.SourceRef, ContentHash: record.ContentHash, SourceType: "user", SourceTime: time.Now()}
	t.Cleanup(func() {
		db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemorySource{})
		db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemoryIndexOutbox{})
		db.Unscoped().Where("id = ?", item.ID).Delete(&modules.MemoryItem{})
		db.Unscoped().Delete(&record)
		db.Unscoped().Delete(&area)
	})
	if err := dao.UpsertResponseStrategy(ctx, &item, source, "chat_area:"+area.ID); err != nil {
		t.Fatal(err)
	}
	sources, err := dao.ListSources(ctx, item.ID)
	if err != nil || len(sources) != 1 || sources[0].ChatRecordID == nil || *sources[0].ChatRecordID != record.ID {
		t.Fatalf("未绑定有效反馈来源: %+v err=%v", sources, err)
	}
	if err := db.Model(&record).Update("forgotten_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := dao.RevokeChatRecordSources(ctx, record.ID, record.UserID, "withdrawn"); err != nil {
		t.Fatal(err)
	}
	replay := item
	replay.ID = ""
	if err := dao.UpsertResponseStrategy(ctx, &replay, source, "chat_area:"+area.ID); err != nil || replay.ID != "" {
		t.Fatalf("已撤销反馈不能重放: id=%q err=%v", replay.ID, err)
	}
}

func TestPostgresNullableUUIDAndMemberScope(t *testing.T) {
	db, dao := openPostgresMemoryTest(t)
	ctx := context.Background()

	areaID := "pg-test-" + uuid.NewString()
	item := modules.MemoryItem{
		Scope: modules.ScopeChatArea, ChatAreaID: areaID, Kind: modules.KindFact,
		FactKey: "nullable", Content: "nullable uuid integration test", Status: modules.StatusActive,
		Confidence: 1, Importance: 1,
	}
	source := modules.MemorySource{SourceTime: time.Now(), ContentHash: uuid.NewString()}
	if err := dao.UpsertMemory(ctx, &item, &source, "chat_area:"+areaID); err != nil {
		t.Fatal(err)
	}
	execution := modules.PluginExecution{
		ID: uuid.NewString(), PluginPPID: "integration", PluginName: "integration", Entry: "command",
		Status: "done", StartedAt: time.Now(),
	}
	if err := dao.SavePluginExecution(ctx, &execution); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemorySource{})
		db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemoryIndexOutbox{})
		db.Unscoped().Where("id = ?", item.ID).Delete(&modules.MemoryItem{})
		db.Where("id = ?", execution.ID).Delete(&modules.PluginExecution{})
	})

	var itemNullCount int64
	if err := db.Model(&modules.MemoryItem{}).
		Where("id = ? AND supersedes_id IS NULL AND plugin_execution_id IS NULL", item.ID).
		Count(&itemNullCount).Error; err != nil {
		t.Fatal(err)
	}
	var sourceNullCount int64
	if err := db.Model(&modules.MemorySource{}).
		Where("memory_item_id = ? AND plugin_execution_id IS NULL", item.ID).
		Count(&sourceNullCount).Error; err != nil {
		t.Fatal(err)
	}
	var executionNullCount int64
	if err := db.Model(&modules.PluginExecution{}).
		Where("id = ? AND parent_execution_id IS NULL", execution.ID).
		Count(&executionNullCount).Error; err != nil {
		t.Fatal(err)
	}
	if itemNullCount != 1 || sourceNullCount != 1 || executionNullCount != 1 {
		t.Fatalf("optional UUIDs were not stored as NULL: item=%d source=%d execution=%d", itemNullCount, sourceNullCount, executionNullCount)
	}

	userA, userB := int64(1), int64(2)
	for _, userID := range []int64{userA, userB} {
		member := modules.MemoryItem{
			Scope: modules.ScopeChatArea, ChatAreaID: areaID, SubjectUserID: &userID, Kind: modules.KindProfile,
			FactKey: "member-" + uuid.NewString(), Content: "member scoped", Status: modules.StatusActive,
			Confidence: 1, Importance: 1,
		}
		memberSource := modules.MemorySource{SourceTime: time.Now(), ContentHash: uuid.NewString()}
		if err := dao.UpsertMemory(ctx, &member, &memberSource, "chat_area:"+areaID); err != nil {
			t.Fatal(err)
		}
		defer db.Where("memory_item_id = ?", member.ID).Delete(&modules.MemorySource{})
		defer db.Where("memory_item_id = ?", member.ID).Delete(&modules.MemoryIndexOutbox{})
		defer db.Unscoped().Where("id = ?", member.ID).Delete(&modules.MemoryItem{})
	}
	items, err := dao.RecentMemory(ctx, areaID, []int64{userA}, []modules.MemoryKind{modules.KindProfile}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].SubjectUserID == nil || *items[0].SubjectUserID != userA {
		t.Fatalf("postgres member scope leaked: %+v", items)
	}
}

func TestPostgresCompactionQueueAndCoverage(t *testing.T) {
	db, dao := openPostgresMemoryTest(t)
	ctx := context.Background()
	areaID := "pg-test-" + uuid.NewString()
	t.Cleanup(func() {
		db.Where("chat_area_id = ?", areaID).Delete(&modules.MemoryFormationJob{})
		db.Where("chat_area_id = ?", areaID).Delete(&modules.MemoryWorkingState{})
		db.Where("chat_area_id = ?", areaID).Delete(&modules.MemoryPolicy{})
	})
	if err := dao.EnqueueFormation(ctx, areaID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var pending modules.MemoryFormationJob
	if err := db.Where("chat_area_id = ?", areaID).First(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if err := dao.EnqueueFormation(ctx, areaID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := dao.EnqueueFormation(ctx, areaID, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var jobs []modules.MemoryFormationJob
	if err := db.Where("chat_area_id = ?", areaID).Find(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ID != pending.ID || !jobs[0].AvailableAt.Before(pending.AvailableAt) {
		t.Fatalf("待处理任务未合并或加速: %+v", jobs)
	}
	state := &modules.MemoryWorkingState{ChatAreaID: areaID, CoveredObservations: []string{"old"}}
	if err := dao.SaveWorkingState(ctx, state); err != nil {
		t.Fatal(err)
	}
	state.CoveredObservations = []string{"current"}
	if err := dao.SaveWorkingState(ctx, state); err != nil {
		t.Fatal(err)
	}
	loaded, err := dao.GetWorkingState(ctx, areaID)
	if err != nil || loaded == nil || len(loaded.CoveredObservations) != 1 || loaded.CoveredObservations[0] != "current" {
		t.Fatalf("工作窗口覆盖状态未持久化: %+v err=%v", loaded, err)
	}
	policy, err := dao.GetPolicy(ctx, areaID)
	if err != nil {
		t.Fatal(err)
	}
	policy.ID, policy.ChatAreaID, policy.ScopeKey = "", areaID, "chat_area:"+areaID
	policy.Enabled, policy.IdleFormationSeconds = false, 0
	if err := dao.SavePolicy(ctx, &policy); err != nil {
		t.Fatal(err)
	}
	saved, err := dao.GetPolicy(ctx, areaID)
	if err != nil || saved.Enabled || saved.IdleFormationSeconds != 0 {
		t.Fatalf("会话策略的显式零值未持久化: %+v err=%v", saved, err)
	}
}

func TestPostgresForgetChatAreaEvidence(t *testing.T) {
	db, dao := openPostgresMemoryTest(t)
	ctx := context.Background()
	if err := db.AutoMigrate(&models.ChatArea{}, &models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	area := models.ChatArea{ID: uuid.NewString(), AreaType: models.AreaTypeGroup, TargetID: 56284}
	other := models.ChatArea{ID: uuid.NewString(), AreaType: models.AreaTypePrivate, TargetID: 56284}
	for _, a := range []models.ChatArea{area, other} {
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Unscoped().Delete(&a) })
	}
	record := models.ChatRecord{
		ChatAreaID: area.ID, UserID: 42, Source: models.ChatSourceUser, Role: "user", SourceRef: "300",
		Content: "待撤销的语句",
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Unscoped().Delete(&record) })
	state := modules.MemoryWorkingState{ID: uuid.NewString(), ChatAreaID: area.ID, Summary: "包含待撤销的工作摘要"}
	if err := db.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Delete(&state) })
	var items []*modules.MemoryItem
	for _, a := range []models.ChatArea{area, other} {
		item := &modules.MemoryItem{
			Scope: modules.ScopeChatArea, ChatAreaID: a.ID, Kind: modules.KindFact, FactKey: "evidence-test",
			Status: modules.StatusActive, Content: "旧版以 OneBot ID 关联的事实", Confidence: 1,
		}
		source := modules.MemorySource{
			OneBotMessageID: record.SourceRef, ContentHash: uuid.NewString(), SourceType: models.ChatSourceUser, SourceTime: time.Now(),
		}
		if err := dao.UpsertMemory(ctx, item, &source, "chat_area:"+a.ID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemoryIndexOutbox{})
			db.Where("memory_item_id = ?", item.ID).Delete(&modules.MemorySource{})
			db.Unscoped().Delete(item)
		})
		items = append(items, item)
	}
	revoked, err := dao.ForgetEvidence(ctx, record.ID, 0, "test")
	if err != nil || revoked != 1 {
		t.Fatalf("revoked sources = %v, err = %v", revoked, err)
	}
	if err := db.First(&record, record.ID).Error; err != nil || record.ForgottenAt == nil || record.Content != "" {
		t.Fatalf("forgotten evidence: %+v %v", record, err)
	}
	for i, want := range []modules.MemoryStatus{modules.StatusDisabled, modules.StatusActive} {
		item, err := dao.GetMemoryByID(ctx, items[i].ID)
		if err != nil || item.Status != want {
			t.Fatalf("memory %d: %+v %v", i, item, err)
		}
	}
	working, err := dao.GetWorkingState(ctx, area.ID)
	if err != nil || working != nil {
		t.Fatalf("working state was not cleared: %+v %v", working, err)
	}
	revoked, err = dao.ForgetEvidence(ctx, record.ID, 0, "test retry")
	if err != nil || revoked != 0 {
		t.Fatalf("retry revoked sources = %v, err = %v", revoked, err)
	}
}
