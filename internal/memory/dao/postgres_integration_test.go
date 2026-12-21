package dao

import (
	"context"
	"os"
	"testing"
	"time"

	"JuanNiang-Neo/internal/memory/modules"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPostgresNullableUUIDAndMemberScope(t *testing.T) {
	dsn := os.Getenv("TEST_PG_DSN")
	if dsn == "" {
		t.Skip("TEST_PG_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE EXTENSION IF NOT EXISTS pg_trgm").Error; err != nil {
		t.Fatal(err)
	}
	dao := NewDao(db)
	ctx := context.Background()
	if err := dao.Setup(ctx); err != nil {
		t.Fatal(err)
	}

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
