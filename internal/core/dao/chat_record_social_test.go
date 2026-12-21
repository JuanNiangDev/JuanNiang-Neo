package dao

import (
	"context"
	"testing"

	"JuanNiang-Neo/internal/core/models"
)

func TestChatRecordForgetEvidenceKeepsAppendOnlyTombstone(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	area := models.ChatArea{ID: "11111111-1111-1111-1111-111111111111", AreaType: models.AreaTypeGroup, TargetID: 10001}
	if err := db.Create(&area).Error; err != nil {
		t.Fatal(err)
	}
	dao := NewChatRecordDAO(db)
	record := models.ChatRecord{
		ChatAreaID: area.ID, UserID: 42, Role: "user", Content: "请记住我喜欢咖啡",
		ContentHash: "immutable-hash", Source: models.ChatSourceUser, SourceRef: "msg-1",
		ToolCalls: models.JSONMap{"name": "tool"}, Metadata: models.JSONMap{"nickname": "Alice"},
	}
	if err := dao.Create(ctx, &record); err != nil {
		t.Fatal(err)
	}
	if err := dao.ForgetEvidence(ctx, record.ID, 42, "用户要求遗忘"); err != nil {
		t.Fatal(err)
	}
	forgotten, err := dao.GetByID(ctx, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if forgotten.Content != "" || forgotten.ContentHash != "immutable-hash" || forgotten.ForgottenAt == nil {
		t.Fatalf("原文证据 tombstone 不完整: %+v", forgotten)
	}
	if forgotten.ForgottenByUserID == nil || *forgotten.ForgottenByUserID != 42 || forgotten.ForgetReason != "用户要求遗忘" {
		t.Fatalf("遗忘审计字段不完整: %+v", forgotten)
	}
	if len(forgotten.ToolCalls) != 0 || len(forgotten.Metadata) != 0 {
		t.Fatalf("遗忘后仍保留可识别附加信息: tool=%+v metadata=%+v", forgotten.ToolCalls, forgotten.Metadata)
	}
}
