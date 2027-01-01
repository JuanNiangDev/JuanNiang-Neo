package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"JuanNiang-Neo/internal/chatarea/dao"
	"JuanNiang-Neo/internal/chatarea/modules"
	"JuanNiang-Neo/internal/core/models"
	memdao "JuanNiang-Neo/internal/memory/dao"
	memmodels "JuanNiang-Neo/internal/memory/modules"
)

func TestEvidenceIncludesLegacyAndEnforcesAreaAndRedaction(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	defer conn.Close()
	if err := db.AutoMigrate(&models.ChatRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := memdao.NewDao(db).Setup(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := []models.ChatRecord{
		{ChatAreaID: "group", Role: "user", Content: "旧版可见原文", CreatedAt: time.Now().Add(-365 * 24 * time.Hour)},
		{ChatAreaID: "group", Role: "user", Source: "user", Content: "验证码 123456", ToolCalls: models.JSONMap{"token": "secret"}},
		{ChatAreaID: "private", Role: "user", Source: "user", Content: "私聊内容"},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&rows[0]).UpdateColumn("source", "").Error; err != nil {
		t.Fatal(err)
	}
	source := memmodels.MemorySource{ID: "source", MemoryItemID: "item", ChatRecordID: &rows[0].ID, ContentHash: "hash"}
	if err := db.Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	svc := &Service{dao: dao.NewDAO(db)}
	ctx := context.Background()
	list, total, err := svc.Evidence(ctx, "group", modules.EvidenceFilter{Limit: 20})
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("all evidence: %v %d %+v", err, total, list)
	}
	for _, view := range list {
		single, err := svc.EvidenceByID(ctx, "group", view.ID)
		if err != nil || single.Content != view.Content {
			t.Fatalf("list/detail differ: %+v %v", single, err)
		}
		if view.ID == rows[1].ID && (!view.Redacted || view.Content != "" || view.ToolSummary != "") {
			t.Fatalf("secret leaked: %+v", view)
		}
		if view.ID == rows[0].ID && view.ReferencedCount != 1 {
			t.Fatal("legacy reference missing")
		}
	}
	if _, err := svc.EvidenceByID(ctx, "group", rows[2].ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-area access: %v", err)
	}
	now := time.Now()
	if err := db.Model(&rows[0]).Update("forgotten_at", now).Error; err != nil {
		t.Fatal(err)
	}
	revoked, err := svc.EvidenceByID(ctx, "group", rows[0].ID)
	if err != nil || revoked.ForgottenAt == nil || revoked.Content != "" || revoked.ToolSummary != "" {
		t.Fatalf("revoked body exposed: %+v %v", revoked, err)
	}
	_, total, err = svc.Evidence(ctx, "group", modules.EvidenceFilter{Status: "revoked", Source: "legacy", Limit: 20})
	if err != nil || total != 1 {
		t.Fatalf("revoked legacy filtering: %d %v", total, err)
	}
}
