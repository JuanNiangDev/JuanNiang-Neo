package dao

import (
	"context"
	"testing"

	"JuanNiang-Neo/internal/core/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestLongTermMemoryItemGetByIDsAndChatArea(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.LongTermMemoryItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	d := NewLongTermMemoryItemDAO(db)
	ctx := context.Background()
	items := []models.LongTermMemoryItem{
		{ID: "11111111-1111-1111-1111-111111111111", ChatAreaID: "area-group", Content: "群聊秘密"},
		{ID: "22222222-2222-2222-2222-222222222222", ChatAreaID: "area-private", Content: "私聊秘密"},
	}
	for i := range items {
		if err := d.Create(ctx, &items[i]); err != nil {
			t.Fatalf("create item: %v", err)
		}
	}

	ids := []string{items[0].ID, items[1].ID}
	got, err := d.GetByIDsAndChatArea(ctx, ids, "area-group")
	if err != nil {
		t.Fatalf("scoped get: %v", err)
	}
	if len(got) != 1 || got[0].ID != items[0].ID {
		t.Fatalf("跨 ChatArea 记忆未被过滤: %+v", got)
	}

	areaIDs, err := d.ListIDsByChatArea(ctx, "area-private")
	if err != nil {
		t.Fatalf("list scoped ids: %v", err)
	}
	if len(areaIDs) != 1 || areaIDs[0] != items[1].ID {
		t.Fatalf("候选集未按 ChatArea 隔离: %v", areaIDs)
	}
}
