package migration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"JuanNiang-Neo/internal/core/models"
	memdao "JuanNiang-Neo/internal/memory/dao"
	"JuanNiang-Neo/internal/memory/modules"
)

func migrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	return db
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func seedLegacy(t *testing.T, db *gorm.DB) {
	t.Helper()
	group, private := "group", "private"
	if db.Dialector.Name() == "postgres" {
		group = "aaaaaaaa-0000-4000-8000-000000000001"
		private = "aaaaaaaa-0000-4000-8000-000000000002"
	}
	must(t, db.AutoMigrate(&models.ChatArea{}, &legacyShort{}, &legacyLongConfig{}, &legacyMemory{}, &legacySkill{}))
	must(t, db.Create(&models.ChatArea{ID: group, AreaType: models.AreaTypeGroup, TargetID: 123}).Error)
	must(t, db.Create(&models.ChatArea{ID: private, AreaType: models.AreaTypePrivate, TargetID: 123}).Error)
	must(t, db.Create(&legacyShort{ID: "config", ChatAreaID: group, WindowSize: 60, AutoCompact: false}).Error)
	must(t, db.Create(&legacyShort{ID: "invalid-window", ChatAreaID: private, WindowSize: 5000}).Error)
	must(t, db.Create(&legacyLongConfig{ID: "long-config", ChatAreaID: group, HotAreaSize: 12, HotMemoryTTL: 99, GCIntervalDays: 5}).Error)
	must(t, db.Create(&[]legacyMemory{
		{ID: "a", ChatAreaID: group, Content: "群内约定周末开会", CreatedAt: time.Now().Add(-24 * time.Hour)},
		{ID: "b", ChatAreaID: private, Content: "私聊中的稳定偏好", CreatedAt: time.Now()},
		{ID: "secret", ChatAreaID: group, Content: "验证码 123456"},
		{ID: "orphan", ChatAreaID: "missing", Content: "无归属内容"},
	}).Error)
	must(t, db.Create(&legacySkill{ID: "global", Content: "使用简短自然的表达"}).Error)
}
func TestDryRunDoesNotCreateOrChangeTables(t *testing.T) {
	db := migrationDB(t)
	seedLegacy(t, db)
	before, _ := db.Migrator().GetTables()
	report, err := Run(context.Background(), db, true)
	must(t, err)
	after, _ := db.Migrator().GetTables()
	if len(before) != len(after) || db.Migrator().HasTable(&modules.MemoryItem{}) {
		t.Fatalf("dry run wrote schema: %v -> %v", before, after)
	}
	if report.Run.Added != 5 || report.Run.Skipped != 3 {
		t.Fatalf("unexpected preview: %+v", report.Run)
	}
	var old legacyShort
	must(t, db.First(&old, "id = ?", "config").Error)
	if old.WindowSize != 60 || old.AutoCompact {
		t.Fatal("source changed")
	}
}
func TestMigrationResumePreservesPolicyAndDeletedTargets(t *testing.T) {
	db := migrationDB(t)
	seedLegacy(t, db)
	ctx := context.Background()
	d := memdao.NewDao(db)
	must(t, d.Setup(ctx))
	policy, err := d.GetPolicy(ctx, "")
	must(t, err)
	policy.ID = "existing"
	policy.ScopeKey = "chat_area:group"
	policy.ChatAreaID = "group"
	policy.WorkingWindow = 75
	policy.Enabled = false
	must(t, d.SavePolicy(ctx, &policy))
	must(t, db.Create(&[]modules.AgentPersonaItem{
		{ID: "core1", Layer: "core", Content: "我是卷娘", Status: modules.StatusActive},
		{ID: "core2", Layer: "core", Content: "我是卷娘", Status: modules.StatusDisabled},
		{ID: "core3", Layer: "core", Content: "耐心交流", Status: modules.StatusDisabled},
	}).Error)
	first, err := Run(ctx, db, false)
	must(t, err)
	if first.Run.Status != "completed" {
		t.Fatalf("migration failed: %+v", first)
	}
	saved, err := d.GetPolicy(ctx, "group")
	must(t, err)
	if saved.WorkingWindow != 75 || saved.Enabled {
		t.Fatalf("existing policy replaced: %+v", saved)
	}
	saved, err = d.GetPolicy(ctx, "private")
	must(t, err)
	if saved.WorkingWindow != 100 || !saved.Enabled || saved.IdleFormationSeconds != 120 {
		t.Fatalf("unsafe defaults: %+v", saved)
	}
	var items []modules.MemoryItem
	must(t, db.Order("chat_area_id").Find(&items).Error)
	if len(items) != 2 {
		t.Fatalf("unsafe items imported: %+v", items)
	}
	var sources int64
	must(t, db.Model(&modules.MemorySource{}).Where("content_hash <> '' AND source_type = ?", "legacy_import").Count(&sources).Error)
	if sources != 2 {
		t.Fatal("missing provenance")
	}
	var outbox int64
	must(t, db.Model(&modules.MemoryIndexOutbox{}).Count(&outbox).Error)
	if outbox != 2 {
		t.Fatal("outbox not transactional")
	}
	var prompts []models.Prompt
	must(t, db.Find(&prompts).Error)
	if len(prompts) != 2 {
		t.Fatalf("persona duplicated: %+v", prompts)
	}
	for _, p := range prompts {
		if p.Content == "耐心交流" && p.IsActive {
			t.Fatal("disabled persona activated")
		}
	}
	must(t, db.Delete(&items[0]).Error)
	must(t, db.Delete(&prompts[0]).Error)
	// Simulate interruption after committed target/ledger batches; later source continues.
	must(t, db.Create(&legacyMemory{ID: "later", ChatAreaID: "group", Content: "后来新增的历史记录"}).Error)
	second, err := Run(ctx, db, false)
	must(t, err)
	if second.Run.Added != 1 || second.Run.Failed != 0 {
		t.Fatalf("retry not incremental: %+v", second.Run)
	}
	var count int64
	must(t, db.Model(&modules.MemoryItem{}).Count(&count).Error)
	if count != 2 {
		t.Fatal("deleted memory resurrected")
	}
	must(t, db.Model(&models.Prompt{}).Count(&count).Error)
	if count != 1 {
		t.Fatal("deleted persona resurrected")
	}
	must(t, db.Model(&modules.AgentPersonaItem{}).Where("layer = ? AND status = ?", "learned_style", modules.StatusCandidate).Count(&count).Error)
	if count != 1 {
		t.Fatal("legacy skill activated or duplicated")
	}
}
func TestEmptyLegacyTablesAreOptional(t *testing.T) {
	db := migrationDB(t)
	report, err := Run(context.Background(), db, false)
	must(t, err)
	if len(report.Results) != 0 || report.Run.Failed != 0 {
		t.Fatalf("empty install failed: %+v", report)
	}
}

func TestFailedConversionRollsBackLedgerAndResumes(t *testing.T) {
	db := migrationDB(t)
	seedLegacy(t, db)
	ctx := context.Background()
	must(t, memdao.NewDao(db).Setup(ctx))
	must(t, db.Exec(`CREATE TRIGGER fail_one BEFORE INSERT ON memory_items WHEN NEW.content = '群内约定周末开会' BEGIN SELECT RAISE(ABORT, 'simulated transient failure'); END`).Error)
	first, err := Run(ctx, db, false)
	if err == nil || first.Run.Failed != 1 {
		t.Fatalf("transient failure not reported: %+v %v", first.Run, err)
	}
	var count int64
	must(t, db.Model(&modules.MemoryMigrationRecord{}).Where("source_key = ?", "legacy-memory:a").Count(&count).Error)
	if count != 0 {
		t.Fatal("failed source was marked complete")
	}
	must(t, db.Model(&modules.MemoryIndexOutbox{}).Count(&count).Error)
	if count != 1 {
		t.Fatalf("failed transaction left orphan outbox: %d", count)
	}
	must(t, db.Exec("DROP TRIGGER fail_one").Error)
	second, err := Run(ctx, db, false)
	must(t, err)
	if second.Run.Added != 1 || second.Run.Failed != 0 {
		t.Fatalf("resume did not converge: %+v", second.Run)
	}
}
func TestDryRunDeduplicatesCoreWithinRun(t *testing.T) {
	db := migrationDB(t)
	ctx := context.Background()
	must(t, memdao.NewDao(db).Setup(ctx))
	must(t, db.Create(&[]modules.AgentPersonaItem{
		{ID: "one", Layer: "core", Content: "同一人格", Status: modules.StatusActive},
		{ID: "two", Layer: "core", Content: "同一人格", Status: modules.StatusActive},
	}).Error)
	report, err := Run(ctx, db, true)
	must(t, err)
	if report.Run.Added != 1 || report.Run.Reused != 1 {
		t.Fatalf("preview mismatch: %+v", report.Run)
	}
}
